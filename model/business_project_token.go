package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"gorm.io/gorm"
)

// BusinessProjectTokenCreateInput describes provisioning a project API key from
// the console. The key is always owned by the project owner account, so a
// platform manager provisioning on behalf of a customer never creates a key
// under their own wallet.
type BusinessProjectTokenCreateInput struct {
	Name           string `json:"name"`
	UnlimitedQuota bool   `json:"unlimited_quota"`
	RemainQuota    int    `json:"remain_quota"`
	ExpiredTime    int64  `json:"expired_time"`
}

// CreateBusinessProjectToken creates and binds a project API key atomically, so
// a console user never has to know or type a numeric key ID. The response only
// carries a masked key: the owner retrieves the credential from their own key
// list, so a platform manager provisioning on behalf of a customer never holds
// a credential that bills that customer.
func CreateBusinessProjectToken(projectID int, input BusinessProjectTokenCreateInput, actor BusinessActor) (*Token, error) {
	name := strings.TrimSpace(input.Name)
	if projectID <= 0 || name == "" || len(name) > 50 || !actor.valid() {
		return nil, errors.New("project, a token name of at most 50 characters, and actor are required")
	}
	if !input.UnlimitedQuota && (input.RemainQuota < 0 || input.RemainQuota > common.MaxQuota) {
		return nil, errors.New("token quota is out of range")
	}
	expiredTime := input.ExpiredTime
	if expiredTime == 0 {
		expiredTime = -1
	}

	var token *Token
	err := DB.Transaction(func(tx *gorm.DB) error {
		var project BusinessProject
		if err := lockForUpdate(tx).First(&project, projectID).Error; err != nil {
			return err
		}
		if project.Status != BusinessProjectStatusEnabled {
			return errors.New("project is disabled")
		}
		// A manager provisioning a key on someone else's wallet must not hand out
		// unbounded spend: without a project budget cap and without a token quota,
		// the key would grant unlimited access to the owner's balance. The owner
		// creating their own key is unaffected, since they can already do that.
		if actor.UserId != project.OwnerUserId && input.UnlimitedQuota && project.BudgetQuota <= 0 {
			return errors.New("an unlimited project key requires a project budget cap")
		}
		var owned int64
		if err := tx.Model(&Token{}).Where("user_id = ?", project.OwnerUserId).Count(&owned).Error; err != nil {
			return err
		}
		if int(owned) >= operation_setting.GetMaxUserTokens() {
			return errors.New("the project owner has reached the maximum number of API keys")
		}
		key, err := common.GenerateKey()
		if err != nil {
			return err
		}
		now := common.GetTimestamp()
		token = &Token{
			UserId:         project.OwnerUserId,
			ProjectId:      project.Id,
			Name:           name,
			Key:            key,
			Status:         common.TokenStatusEnabled,
			CreatedTime:    now,
			AccessedTime:   now,
			ExpiredTime:    expiredTime,
			RemainQuota:    input.RemainQuota,
			UnlimitedQuota: input.UnlimitedQuota,
		}
		if err := tx.Create(token).Error; err != nil {
			return err
		}
		return createBusinessAuditEvent(tx, actor, "project.token.create", "token", token.Id, "", nil, tokenAuditSnapshot(*token))
	})
	if err != nil {
		return nil, err
	}
	// The plaintext key is never returned: a platform manager provisioning on
	// behalf of a customer must not end up holding a credential that bills the
	// customer. The owner reads it from their own key list.
	token.Key = token.GetMaskedKey()
	return token, nil
}

// UnbindBusinessProjectToken detaches a key from its project. Binding was
// originally permanent, which made a mistyped key ID unrecoverable; the
// immutable link is instead preserved by the append-only BusinessConsumption
// projection, which keeps project_id alongside token_id and request_id, so
// historical attribution survives an unbind even when LOG_DB is separate.
func UnbindBusinessProjectToken(projectID, tokenID int, reason string, actor BusinessActor) error {
	reason = strings.TrimSpace(reason)
	if projectID <= 0 || tokenID <= 0 || reason == "" || !actor.valid() {
		return errors.New("project, token, unbind reason, and actor are required")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var project BusinessProject
		if err := lockForUpdate(tx).First(&project, projectID).Error; err != nil {
			return err
		}
		var token Token
		if err := lockForUpdate(tx).First(&token, tokenID).Error; err != nil {
			return err
		}
		if token.ProjectId != project.Id {
			return errors.New("token is not bound to this project")
		}
		if cacheErr := invalidateTokenCacheForMutation(token.Key); cacheErr != nil {
			common.SysLog("failed to invalidate token cache before project unbind: " + cacheErr.Error())
		}
		before := tokenAuditSnapshot(token)
		if err := tx.Model(&Token{}).Where("id = ?", tokenID).Update("project_id", 0).Error; err != nil {
			return err
		}
		// Requests authorized before the unbind still hold project budget. Their
		// settlement can no longer resolve a project binding, so an unreleased
		// hold would consume project budget forever.
		if err := tx.Model(&BusinessProjectBudgetReservation{}).
			Where("project_id = ? AND token_id = ? AND status = ?", project.Id, tokenID, projectBudgetReservationStatusReserved).
			Update("status", projectBudgetReservationStatusReleased).Error; err != nil {
			return err
		}
		after := before
		after.ProjectId = 0
		return createBusinessAuditEvent(tx, actor, "project.token.unbind", "token", tokenID, reason, before, after)
	})
}

// ListBusinessProjectTokenCandidates returns the keys that may still be bound to
// a project: the project owner's own keys, either unbound or already bound to
// this project. Any other key is rejected by SetBusinessProjectToken, so it is
// never offered as a choice.
func ListBusinessProjectTokenCandidates(projectID int) ([]*Token, error) {
	if projectID <= 0 {
		return nil, errors.New("invalid project id")
	}
	var project BusinessProject
	if err := DB.Select("id", "owner_user_id").First(&project, projectID).Error; err != nil {
		return nil, err
	}
	tokens := make([]*Token, 0)
	if err := DB.
		Where("user_id = ? AND (project_id = 0 OR project_id = ?)", project.OwnerUserId, project.Id).
		Order("id desc").
		Limit(200).
		Find(&tokens).Error; err != nil {
		return nil, err
	}
	for _, token := range tokens {
		token.Key = token.GetMaskedKey()
	}
	return tokens, nil
}

// ListOwnedBusinessProjects lets an enterprise owner pick a project while
// creating their own key, so self-service keys can be project-scoped without a
// platform manager intervening.
func ListOwnedBusinessProjects(userID int) ([]*BusinessProject, error) {
	if userID <= 0 {
		return nil, errors.New("invalid user id")
	}
	projects := make([]*BusinessProject, 0)
	if err := DB.Where("owner_user_id = ?", userID).Order("id desc").Find(&projects).Error; err != nil {
		return nil, err
	}
	return projects, nil
}

// ValidateBusinessProjectTokenOwnership guards self-service project binding: a
// key may only join a project the caller owns and that is still enabled. This
// mirrors the check SetBusinessProjectToken performs for console assignment.
func ValidateBusinessProjectTokenOwnership(projectID, userID int) error {
	if projectID <= 0 {
		return nil
	}
	if userID <= 0 {
		return errors.New("invalid user")
	}
	var project BusinessProject
	if err := DB.Select("id", "owner_user_id", "status").First(&project, projectID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("project not found")
		}
		return err
	}
	if project.OwnerUserId != userID {
		return errors.New("project does not belong to this account")
	}
	if project.Status != BusinessProjectStatusEnabled {
		return errors.New("project is disabled")
	}
	return nil
}

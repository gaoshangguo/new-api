package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Deleting a business project is a soft, non-destructive disassociation: keys,
// consumption records, ledger entries and statements are commercial evidence and
// must survive. The project row itself is soft-deleted so historical attribution
// stays resolvable, while every key is detached and every pending budget hold is
// released so no quota stays frozen against a project nobody can see.

// DeleteBusinessProject retires a project and detaches its keys.
//
// A project that still holds unreconciled budget reservations is refused: those
// holds represent money already committed against a wallet, and deleting the
// project would leave the reservation permanently unsettled.
func DeleteBusinessProject(projectID int, reason string, actor BusinessActor) error {
	reason = strings.TrimSpace(reason)
	if projectID <= 0 || reason == "" || !actor.valid() {
		return errors.New("project, delete reason, and actor are required")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var project BusinessProject
		if err := lockForUpdate(tx).First(&project, projectID).Error; err != nil {
			return err
		}
		var pending int64
		if err := tx.Model(&BusinessProjectBudgetReservation{}).
			Where("project_id = ? AND status = ?", project.Id, projectBudgetReservationStatusOverBudgetPendingReconcile).
			Count(&pending).Error; err != nil {
			return err
		}
		if pending > 0 {
			return errors.New("project has budget reservations awaiting reconciliation")
		}

		// Release every outstanding hold first: once the project is gone, a
		// settlement can no longer resolve the binding and the hold would be stuck.
		if err := tx.Model(&BusinessProjectBudgetReservation{}).
			Where("project_id = ? AND status = ?", project.Id, projectBudgetReservationStatusReserved).
			Update("status", projectBudgetReservationStatusReleased).Error; err != nil {
			return err
		}

		// Detach keys instead of deleting them. The key is a customer credential;
		// deleting it would revoke live traffic without warning, and the owner can
		// always re-scope it to another project.
		tokens := make([]Token, 0)
		if err := tx.Unscoped().Select("id", "key", "user_id", "project_id").
			Where("project_id = ?", project.Id).Find(&tokens).Error; err != nil {
			return err
		}
		for _, token := range tokens {
			if cacheErr := invalidateTokenCacheForMutation(token.Key); cacheErr != nil {
				common.SysLog("failed to invalidate token cache before project delete: " + cacheErr.Error())
			}
		}
		if len(tokens) > 0 {
			if err := tx.Unscoped().Model(&Token{}).
				Where("project_id = ?", project.Id).
				Update("project_id", 0).Error; err != nil {
				return err
			}
		}

		// Reminders are derived state tied to a live project; they carry no
		// commercial value once the project is retired.
		if err := tx.Where("project_id = ?", project.Id).Delete(&BusinessProjectReminder{}).Error; err != nil {
			return err
		}
		if err := tx.Where("project_id = ?", project.Id).Delete(&BusinessProjectBudgetReservation{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", project.Id).Delete(&BusinessProject{}).Error; err != nil {
			return err
		}
		result := businessProjectDeleteResult{
			ProjectId:        project.Id,
			CompanyId:        project.CompanyId,
			DetachedTokenIds: tokenIDsOf(tokens),
		}
		return createBusinessAuditEvent(tx, actor, "project.delete", "project", project.Id, reason, project, result)
	})
}

type businessProjectDeleteResult struct {
	ProjectId        int   `json:"project_id"`
	CompanyId        int   `json:"company_id"`
	DetachedTokenIds []int `json:"detached_token_ids"`
}

func tokenIDsOf(tokens []Token) []int {
	ids := make([]int, 0, len(tokens))
	for _, token := range tokens {
		ids = append(ids, token.Id)
	}
	return ids
}

// DeleteBusinessCompany retires an enterprise customer.
//
// The company row is soft-deleted so billing statements, ledgers and consumptions
// keep resolving their company id. Every project must be deleted first: silently
// cascading would detach an unbounded number of keys and destroy budget controls
// in one click. The wallet owner account is never touched.
func DeleteBusinessCompany(companyID int, reason string, actor BusinessActor) error {
	reason = strings.TrimSpace(reason)
	if companyID <= 0 || reason == "" || !actor.valid() {
		return errors.New("company, delete reason, and actor are required")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var company Company
		if err := lockForUpdate(tx).First(&company, companyID).Error; err != nil {
			return err
		}
		var activeProjects int64
		if err := tx.Model(&BusinessProject{}).Where("company_id = ?", company.Id).Count(&activeProjects).Error; err != nil {
			return err
		}
		if activeProjects > 0 {
			return ErrCompanyHasProjects
		}
		var pendingCredits int64
		if err := tx.Model(&ManualCreditRequest{}).
			Where("company_id = ? AND status IN ?", company.Id, []string{
				ManualAdjustmentStatusPending, ManualAdjustmentStatusEscalated,
			}).Count(&pendingCredits).Error; err != nil {
			return err
		}
		if pendingCredits > 0 {
			return errors.New("company has balance adjustments awaiting review")
		}
		if err := tx.Where("company_id = ?", company.Id).Delete(&CompanyMember{}).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", company.Id).Delete(&Company{}).Error; err != nil {
			return err
		}
		return createBusinessAuditEvent(tx, actor, "company.delete", "company", company.Id, reason, company, nil)
	})
}

var ErrCompanyHasProjects = errors.New("company still has projects; delete them first")

package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// companyMemberMaxCount bounds one enterprise roster so a single request can
// never write an unbounded number of rows.
const companyMemberMaxCount = 100

// CompanyMember binds an enterprise to an additional user account. Membership
// is a roster relationship only: wallet balance stays on the company owner
// account, so binding a member cannot widen an existing wallet's exposure.
// The owner is always an implicit member and is therefore never stored here.
type CompanyMember struct {
	Id        int   `json:"id"`
	CompanyId int   `json:"company_id" gorm:"uniqueIndex:idx_business_company_member,priority:1;index"`
	UserId    int   `json:"user_id" gorm:"uniqueIndex:idx_business_company_member,priority:2;index"`
	AddedBy   int   `json:"added_by"`
	CreatedAt int64 `json:"created_at" gorm:"autoCreateTime"`
}

func (*CompanyMember) TableName() string {
	return "business_company_members"
}

// CompanyMemberView is the roster projection rendered by the platform console.
type CompanyMemberView struct {
	UserId      int    `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Status      int    `json:"status"`
	IsOwner     bool   `json:"is_owner"`
	CreatedAt   int64  `json:"created_at"`
}

// CompanyUserCandidate is a selectable account plus its current enterprise
// binding, so the console can mark occupied accounts before submit instead of
// failing the request.
type CompanyUserCandidate struct {
	Id          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Status      int    `json:"status"`
	CompanyId   int    `json:"company_id"`
	CompanyName string `json:"company_name"`
	IsOwner     bool   `json:"is_owner"`
	// AdoptablePlaceholder marks an owner whose enterprise holds no business data.
	// Registration provisions such a placeholder automatically, so without this
	// flag almost every real account would look unavailable for membership.
	AdoptablePlaceholder bool `json:"adoptable_placeholder"`
}

// ListCompanyMembers returns the owner first, then the stored member rows.
func ListCompanyMembers(companyID int) ([]*CompanyMemberView, error) {
	if companyID <= 0 {
		return nil, errors.New("invalid company id")
	}
	company, err := GetBusinessCompany(companyID)
	if err != nil {
		return nil, err
	}
	var owner User
	if err := DB.Select("id", "username", "display_name", "email", "status").
		First(&owner, company.OwnerUserId).Error; err != nil {
		return nil, err
	}
	members := make([]*CompanyMemberView, 0)
	members = append(members, &CompanyMemberView{
		UserId:      owner.Id,
		Username:    owner.Username,
		DisplayName: owner.DisplayName,
		Email:       owner.Email,
		Status:      owner.Status,
		IsOwner:     true,
		CreatedAt:   company.CreatedAt,
	})

	var rows []CompanyMember
	if err := DB.Where("company_id = ?", companyID).Order("id asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return members, nil
	}
	userIDs := make([]int, 0, len(rows))
	for _, row := range rows {
		userIDs = append(userIDs, row.UserId)
	}
	var users []User
	if err := DB.Select("id", "username", "display_name", "email", "status").
		Where("id IN ?", userIDs).Find(&users).Error; err != nil {
		return nil, err
	}
	userByID := make(map[int]User, len(users))
	for _, user := range users {
		userByID[user.Id] = user
	}
	for _, row := range rows {
		user, ok := userByID[row.UserId]
		if !ok {
			// A removed account keeps the roster readable instead of failing.
			continue
		}
		members = append(members, &CompanyMemberView{
			UserId:      user.Id,
			Username:    user.Username,
			DisplayName: user.DisplayName,
			Email:       user.Email,
			Status:      user.Status,
			CreatedAt:   row.CreatedAt,
		})
	}
	return members, nil
}

// ReplaceCompanyMembers applies the complete non-owner member set for one
// enterprise. The roster must be reviewed (reason) because it is written to the
// immutable audit log.
func ReplaceCompanyMembers(companyID int, userIDs []int, reason string, actor BusinessActor) ([]*CompanyMemberView, error) {
	reason = strings.TrimSpace(reason)
	if companyID <= 0 || !actor.valid() {
		return nil, errors.New("company and actor are required")
	}
	if reason == "" {
		return nil, errors.New("member update reason is required")
	}
	normalized, err := normalizeCompanyMemberIDs(userIDs)
	if err != nil {
		return nil, err
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		var company Company
		if err := lockForUpdate(tx).First(&company, companyID).Error; err != nil {
			return err
		}
		previous := make([]int, 0)
		if err := tx.Model(&CompanyMember{}).Where("company_id = ?", company.Id).
			Order("user_id asc").Pluck("user_id", &previous).Error; err != nil {
			return err
		}
		if err := replaceCompanyMembersInTx(tx, &company, normalized, actor); err != nil {
			return err
		}
		return createBusinessAuditEvent(tx, actor, "company.members.update", "company", company.Id, reason, previous, normalized)
	})
	if err != nil {
		return nil, err
	}
	return ListCompanyMembers(companyID)
}

// SearchCompanyUserCandidates finds accounts eligible for enterprise binding.
// The caller decides how to render the current binding; the query itself stays
// read-only so the console can search on every keystroke.
func SearchCompanyUserCandidates(keyword string, limit int) ([]*CompanyUserCandidate, error) {
	keyword = strings.TrimSpace(keyword)
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	query := DB.Model(&User{}).
		Select("id, username, display_name, email, status").
		Where("role = ?", common.RoleCommonUser)
	if keyword != "" {
		like := "%" + keyword + "%"
		condition := "username LIKE ? OR display_name LIKE ? OR email LIKE ?"
		args := []interface{}{like, like, like}
		if id, err := strconv.Atoi(keyword); err == nil && id > 0 {
			condition += " OR id = ?"
			args = append(args, id)
		}
		query = query.Where(condition, args...)
	}
	items := make([]*CompanyUserCandidate, 0, limit)
	if err := query.Order("id desc").Limit(limit).Scan(&items).Error; err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return items, nil
	}
	ids := make([]int, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.Id)
	}
	companyByID := make(map[int]Company)
	var owned []Company
	if err := DB.Select("id", "name", "owner_user_id").
		Where("owner_user_id IN ?", ids).Find(&owned).Error; err != nil {
		return nil, err
	}
	memberCompanyByUser := make(map[int]int, len(items))
	var memberships []CompanyMember
	if err := DB.Where("user_id IN ?", ids).Find(&memberships).Error; err != nil {
		return nil, err
	}
	memberCompanyIDs := make([]int, 0, len(memberships))
	for _, membership := range memberships {
		memberCompanyByUser[membership.UserId] = membership.CompanyId
		memberCompanyIDs = append(memberCompanyIDs, membership.CompanyId)
	}
	if len(memberCompanyIDs) > 0 {
		var memberCompanies []Company
		if err := DB.Select("id", "name").Where("id IN ?", memberCompanyIDs).Find(&memberCompanies).Error; err != nil {
			return nil, err
		}
		for _, company := range memberCompanies {
			companyByID[company.Id] = company
		}
	}
	for _, item := range items {
		for _, company := range owned {
			if company.OwnerUserId == item.Id {
				item.CompanyId = company.Id
				item.CompanyName = company.Name
				item.IsOwner = true
				break
			}
		}
		if item.CompanyId > 0 {
			continue
		}
		if companyID, ok := memberCompanyByUser[item.Id]; ok {
			item.CompanyId = companyID
			item.CompanyName = companyByID[companyID].Name
		}
	}
	// Registration auto-provisions a placeholder enterprise, so an owner mark by
	// itself would make the account look busy even though joining another
	// enterprise is allowed once that placeholder is adopted. Resolve adoptability
	// for the returned candidates only, keeping the search cheap.
	for _, item := range items {
		if !item.IsOwner {
			continue
		}
		adoptable, err := isAdoptablePlaceholderCompany(DB, item.CompanyId)
		if err != nil {
			return nil, err
		}
		item.AdoptablePlaceholder = adoptable
	}
	return items, nil
}

// placeholderCompanyModels lists every table that carries a company id and
// therefore counts as business data. A placeholder enterprise owns none of them.
//
// BusinessProjectBudgetReservation and BusinessAuditEvent are absent by design:
// reservations hang off a project, and an audit row exists only because the
// transaction it describes was already counted here. CustomerAssignment is also
// absent: every enterprise gets one at creation (the sales owner binding), so
// treating it as business data would make no placeholder adoptable. Its active
// rows are closed as part of the adoption instead.
func businessDataCounters() []interface{} {
	return []interface{}{
		&BusinessProject{}, &BalanceLedger{}, &BusinessConsumption{},
		&BusinessMemberConsumption{},
		&BillingStatement{}, &VoucherGrant{}, &UserVoucher{}, &VoucherRedemption{},
		&ManualCreditRequest{}, &BusinessFollowUp{}, &BusinessProjectReminder{},
	}
}

// isAdoptablePlaceholderCompany reports whether an enterprise can be retired in
// favour of another one. It is intentionally strict: any business row blocks
// adoption, so a customer with a project, balance movement, usage, statement,
// voucher, adjustment or follow-up keeps its own enterprise.
func isAdoptablePlaceholderCompany(db *gorm.DB, companyID int) (bool, error) {
	if companyID <= 0 {
		return false, nil
	}
	for _, counter := range businessDataCounters() {
		var count int64
		if err := db.Model(counter).Where("company_id = ?", companyID).Count(&count).Error; err != nil {
			return false, err
		}
		if count > 0 {
			return false, nil
		}
	}
	return true, nil
}

// adoptPlaceholderCompanyForMember retires the enterprise that registration
// auto-provisioned for an invited account, so that account can join the
// enterprise it was actually invited to.
//
// Registration creates "<username>的企业" for every new account, and membership
// rejects an owner, so without this step virtually no real customer could be
// added as a member. Retirement is limited to a data-free placeholder: it is
// soft-deleted (statements and ledgers keep resolving the id), its active sales
// assignment is closed, and the replacement is recorded in the audit trail.
func adoptPlaceholderCompanyForMember(tx *gorm.DB, company *Company, userID int, actor BusinessActor) error {
	var owned []Company
	if err := tx.Select("id", "name", "owner_user_id").
		Where("owner_user_id = ?", userID).Limit(2).Find(&owned).Error; err != nil {
		return err
	}
	if len(owned) != 1 || owned[0].Id == company.Id {
		return nil
	}
	placeholder := owned[0]
	adoptable, err := isAdoptablePlaceholderCompany(tx, placeholder.Id)
	if err != nil {
		return err
	}
	if !adoptable {
		return nil
	}
	if err := tx.Model(&CustomerAssignment{}).
		Where("company_id = ? AND active = ?", placeholder.Id, true).
		Update("active", false).Error; err != nil {
		return err
	}
	if err := tx.Where("company_id = ?", placeholder.Id).Delete(&CompanyMember{}).Error; err != nil {
		return err
	}
	if err := tx.Where("id = ?", placeholder.Id).Delete(&Company{}).Error; err != nil {
		return err
	}
	return createBusinessAuditEvent(tx, actor, "company.placeholder.adopt", "company", placeholder.Id,
		fmt.Sprintf("member joined company %d", company.Id), placeholder,
		map[string]interface{}{"member_user_id": userID, "joined_company_id": company.Id})
}

func normalizeCompanyMemberIDs(userIDs []int) ([]int, error) {
	seen := make(map[int]struct{}, len(userIDs))
	normalized := make([]int, 0, len(userIDs))
	for _, userID := range userIDs {
		if userID <= 0 {
			return nil, errors.New("member user id must be positive")
		}
		if _, exists := seen[userID]; exists {
			continue
		}
		seen[userID] = struct{}{}
		normalized = append(normalized, userID)
	}
	if len(normalized) > companyMemberMaxCount {
		return nil, fmt.Errorf("an enterprise supports at most %d members", companyMemberMaxCount)
	}
	return normalized, nil
}

func replaceCompanyMembersInTx(tx *gorm.DB, company *Company, userIDs []int, actor BusinessActor) error {
	// The member projection resolves an account to its enterprise from a cached
	// roster, so an updated roster must not be served from the old snapshot.
	defer InvalidateMemberRosterCache()
	rows := make([]CompanyMember, 0, len(userIDs))
	for _, userID := range userIDs {
		if userID == company.OwnerUserId {
			continue
		}
		// A registration-provisioned placeholder enterprise is retired here so the
		// account can join the enterprise it was actually invited to.
		if err := adoptPlaceholderCompanyForMember(tx, company, userID, actor); err != nil {
			return err
		}
		if err := validateCompanyMemberBinding(tx, company.Id, userID); err != nil {
			return err
		}
		rows = append(rows, CompanyMember{CompanyId: company.Id, UserId: userID, AddedBy: actor.UserId})
	}
	if err := tx.Where("company_id = ?", company.Id).Delete(&CompanyMember{}).Error; err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

// validateCompanyMemberBinding enforces the one-enterprise-per-account rule for
// members, mirroring the owner-side constraint that keeps a wallet from being
// shared across two different customer owners.
func validateCompanyMemberBinding(tx *gorm.DB, companyID, userID int) error {
	var user User
	if err := tx.Select("id", "role").First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("user %d does not exist", userID)
		}
		return err
	}
	if user.Role != common.RoleCommonUser {
		return fmt.Errorf("user %d is not an ordinary user", userID)
	}
	var ownedCount int64
	if err := tx.Model(&Company{}).Where("owner_user_id = ? AND id <> ?", userID, companyID).
		Count(&ownedCount).Error; err != nil {
		return err
	}
	if ownedCount > 0 {
		return fmt.Errorf("user %d already owns an enterprise", userID)
	}
	var memberCount int64
	if err := tx.Model(&CompanyMember{}).Where("user_id = ? AND company_id <> ?", userID, companyID).
		Count(&memberCount).Error; err != nil {
		return err
	}
	if memberCount > 0 {
		return fmt.Errorf("user %d already belongs to another enterprise", userID)
	}
	return nil
}

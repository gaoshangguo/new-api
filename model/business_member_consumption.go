package model

import (
	"errors"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BusinessMemberConsumption records what an enterprise member spent from their
// OWN wallet with their own API key.
//
// It is deliberately a separate projection from BusinessConsumption:
//
//   - BusinessConsumption is what the enterprise owes. It only exists for a
//     token bound to a project, and the money leaves the enterprise wallet.
//   - BusinessMemberConsumption explains where the people of an enterprise spend.
//     A member cannot bind their personal key to the enterprise project, so their
//     usage never reaches the enterprise balance, budget, statement or payable
//     amount.
//
// Keeping the two apart is the whole point: folding member usage into the
// company projection would bill the customer twice for one request, which is why
// this is a separate table instead of a nullable column.
type BusinessMemberConsumption struct {
	Id        int    `json:"id"`
	CompanyId int    `json:"company_id" gorm:"index"`
	UserId    int    `json:"user_id" gorm:"index:idx_business_member_consumption_user_created,priority:1"`
	TokenId   int    `json:"token_id" gorm:"uniqueIndex:idx_business_member_consumption_request_token,priority:2"`
	RequestId string `json:"request_id" gorm:"size:64;uniqueIndex:idx_business_member_consumption_request_token,priority:1"`
	ModelName string `json:"model_name" gorm:"size:128"`
	Quota     int    `json:"quota"`
	CreatedAt int64  `json:"created_at" gorm:"autoCreateTime;index:idx_business_member_consumption_user_created,priority:2"`
}

func (BusinessMemberConsumption) BeforeUpdate(*gorm.DB) error {
	return errors.New("business member consumption records are append-only")
}

func (BusinessMemberConsumption) BeforeDelete(*gorm.DB) error {
	return errors.New("business member consumption records are append-only")
}

// memberRosterCache answers "which enterprise does this account belong to?" in
// memory. The consume path runs for every request and must not query the roster
// each time; membership changes are rare and invalidate the snapshot.
type memberRosterCache struct {
	mu        sync.RWMutex
	byUser    map[int]int
	expiresAt int64
}

var memberRoster = &memberRosterCache{}

const memberRosterCacheTTLSeconds = 60

func (c *memberRosterCache) companyOf(userID int) (int, bool) {
	c.mu.RLock()
	if common.GetTimestamp() < c.expiresAt {
		companyID, ok := c.byUser[userID]
		c.mu.RUnlock()
		return companyID, ok
	}
	c.mu.RUnlock()
	c.reload()
	c.mu.RLock()
	defer c.mu.RUnlock()
	companyID, ok := c.byUser[userID]
	return companyID, ok
}

func (c *memberRosterCache) reload() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if common.GetTimestamp() < c.expiresAt && c.byUser != nil {
		return
	}
	rows := make([]CompanyMember, 0)
	if err := DB.Select("company_id", "user_id").Find(&rows).Error; err != nil {
		// Keep serving the previous snapshot: emptying the cache would silently
		// stop the projection instead of surfacing the failure in the log.
		common.SysError("failed to load the enterprise member roster: " + err.Error())
		if c.byUser == nil {
			c.byUser = map[int]int{}
		}
		c.expiresAt = common.GetTimestamp() + memberRosterCacheTTLSeconds
		return
	}
	snapshot := make(map[int]int, len(rows))
	for _, row := range rows {
		snapshot[row.UserId] = row.CompanyId
	}
	c.byUser = snapshot
	c.expiresAt = common.GetTimestamp() + memberRosterCacheTTLSeconds
}

func (c *memberRosterCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.byUser = nil
	c.expiresAt = 0
}

// InvalidateMemberRosterCache must be called after the roster of any enterprise
// changes, so the next request attributes the usage to the right enterprise.
func InvalidateMemberRosterCache() {
	memberRoster.invalidate()
}

type RecordBusinessMemberConsumptionParams struct {
	RequestId string
	UserId    int
	TokenId   int
	Quota     int
	ModelName string
	CreatedAt int64
}

// RecordBusinessMemberConsumption projects a member's personal consumption. It
// is a no-op for a non-member, for a zero-value charge and for a project token,
// because a project token's usage is already billed to the enterprise through
// BusinessConsumption.
func RecordBusinessMemberConsumption(params RecordBusinessMemberConsumptionParams) error {
	if params.RequestId == "" || params.UserId <= 0 || params.TokenId <= 0 || params.Quota <= 0 {
		return nil
	}
	if params.Quota > common.MaxQuota {
		params.Quota = common.MaxQuota
	}
	companyID, ok := memberRoster.companyOf(params.UserId)
	if !ok || companyID <= 0 {
		return nil
	}
	createdAt := params.CreatedAt
	if createdAt <= 0 {
		createdAt = common.GetTimestamp()
	}
	modelName := params.ModelName
	if len(modelName) > 128 {
		modelName = modelName[:128]
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		// A project token is already recorded as enterprise consumption; counting
		// it here as well would report the same money under two owners.
		var token Token
		if err := tx.Select("id", "project_id").Where("id = ?", params.TokenId).First(&token).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if token.ProjectId > 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "request_id"}, {Name: "token_id"}},
			DoNothing: true,
		}).Create(&BusinessMemberConsumption{
			CompanyId: companyID,
			UserId:    params.UserId,
			TokenId:   params.TokenId,
			RequestId: params.RequestId,
			ModelName: modelName,
			Quota:     params.Quota,
			CreatedAt: createdAt,
		}).Error
	})
}

// CompanyMemberConsumptionEntry is one member's personal usage inside the
// observed period. It is informational: the amount was paid from the member's own
// wallet and is never part of what the enterprise owes.
type CompanyMemberConsumptionEntry struct {
	UserId      int    `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Quota       int64  `json:"quota"`
	Calls       int64  `json:"calls"`
	LastAt      int64  `json:"last_at"`
}

type CompanyMemberConsumptionSummary struct {
	// Days is the look-back window the figures cover.
	Days int `json:"days"`
	// TotalQuota and TotalCalls are the member-paid spend inside the window.
	TotalQuota int64 `json:"total_quota"`
	TotalCalls int64 `json:"total_calls"`
	// MemberCount is how many members spent anything inside the window.
	MemberCount int                             `json:"member_count"`
	Members     []CompanyMemberConsumptionEntry `json:"members"`
}

// GetCompanyMemberConsumptionSummary reports member-paid usage for one
// enterprise. It intentionally never adds to the company consumption figures.
func GetCompanyMemberConsumptionSummary(companyID, days, limit int) (*CompanyMemberConsumptionSummary, error) {
	if companyID <= 0 {
		return nil, errors.New("company id is required")
	}
	if days <= 0 || days > 90 {
		days = 30
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	startAt := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix()
	query := DB.Model(&BusinessMemberConsumption{}).
		Select("user_id, COALESCE(SUM(quota), 0) AS quota, COUNT(*) AS calls, MAX(created_at) AS last_at").
		Where("company_id = ? AND created_at >= ?", companyID, startAt)
	entries := make([]CompanyMemberConsumptionEntry, 0)
	if err := query.Group("user_id").Order("quota DESC").Limit(limit).Scan(&entries).Error; err != nil {
		return nil, err
	}
	summary := &CompanyMemberConsumptionSummary{Days: days, Members: entries}
	if len(entries) == 0 {
		return summary, nil
	}
	userIDs := make([]int, 0, len(entries))
	for _, entry := range entries {
		userIDs = append(userIDs, entry.UserId)
	}
	var users []User
	if err := DB.Select("id", "username", "display_name").Where("id IN ?", userIDs).Find(&users).Error; err != nil {
		return nil, err
	}
	byID := make(map[int]User, len(users))
	for _, user := range users {
		byID[user.Id] = user
	}
	for index := range summary.Members {
		if user, ok := byID[summary.Members[index].UserId]; ok {
			summary.Members[index].Username = user.Username
			summary.Members[index].DisplayName = user.DisplayName
		}
		summary.TotalQuota += summary.Members[index].Quota
		summary.TotalCalls += summary.Members[index].Calls
	}
	summary.MemberCount = len(summary.Members)
	return summary, nil
}

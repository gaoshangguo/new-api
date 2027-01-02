package model

import (
	"errors"
	"fmt"
	"sort"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	BillingReportTypeUser    = "user"
	BillingReportTypeCompany = "company"
	BillingReportTypeChannel = "channel"

	BillingReportMaxRows = 100000

	billingReportKindVoucherGrant   = 0
	billingReportKindConsumption    = 1
	billingReportKindLedgerSnapshot = 2
	billingReportKindLedgerPlain    = 3
)

var ErrBillingReportTooLarge = errors.New("billing report contains too many rows; narrow the date range or filters")

// BillingReportFilter selects the data used by the FoxMaas billing report.
// StartAt is inclusive and EndAt is exclusive so adjacent period reports never
// double count a row created at midnight.
type BillingReportFilter struct {
	StartAt     int64
	EndAt       int64
	UserId      int
	CompanyId   int
	ChannelId   int
	OwnerUserId int
	// Reports narrows the workbook to "user", "company" and/or "channel".
	// Empty means all three reports.
	Reports []string
}

type BillingReport struct {
	PeriodStart int64
	PeriodEnd   int64
	Users       []*BillingReportUserBill
	Companies   []*BillingReportCompanyBill
	Channels    []*BillingReportChannelBill
}

// BillingReportEvent is one row of a detail sheet. Amount is the signed wallet
// delta in quota units; VoucherAmount is the signed voucher delta. Balances are
// the running ledger balances after the event.
type BillingReportEvent struct {
	At                  int64
	Type                string
	ModelName           string
	ProjectName         string
	TokenNames          string
	Amount              int64
	VoucherAmount       int64
	Remark              string
	BalanceAfter        int64
	VoucherBalanceAfter int64
}

type BillingReportUserBill struct {
	UserId           int
	Username         string
	DisplayName      string
	TotalConsumption int64
	ClosingBalance   int64
	Events           []BillingReportEvent
}

type BillingReportCompanyBill struct {
	CompanyId          int
	CompanyName        string
	OwnerUserId        int
	OwnerUsername      string
	TotalConsumption   int64
	ClosingBalance     int64
	VoucherConsumption int64
	VoucherBalance     int64
	Events             []BillingReportEvent
}

type BillingReportChannelBill struct {
	ChannelId        int
	ChannelName      string
	TotalConsumption int64
	Events           []BillingReportEvent
}

type billingReportDraftEvent struct {
	event    BillingReportEvent
	kind     int
	sourceId int
}

type billingReportMetadata struct {
	users       map[int]*User
	companies   map[int]*Company
	projects    map[int]*BusinessProject
	tokens      map[int]*Token
	channels    map[int]*Channel
	projectKeys map[int]string
}

func BillingReportIncludes(reports []string, reportType string) bool {
	if len(reports) == 0 {
		return true
	}
	for _, item := range reports {
		if item == reportType {
			return true
		}
	}
	return false
}

// GetBillingReport aggregates the three bills described by FoxMaas账单报表.xlsx:
// user wallet bills, enterprise customer bills and upstream channel usage bills.
func GetBillingReport(filter BillingReportFilter) (*BillingReport, error) {
	if filter.StartAt <= 0 || filter.EndAt <= filter.StartAt {
		return nil, errors.New("invalid billing report period")
	}
	report := &BillingReport{PeriodStart: filter.StartAt, PeriodEnd: filter.EndAt}
	includeUsers := BillingReportIncludes(filter.Reports, BillingReportTypeUser)
	includeCompanies := BillingReportIncludes(filter.Reports, BillingReportTypeCompany)
	includeChannels := BillingReportIncludes(filter.Reports, BillingReportTypeChannel)

	companyScope, err := billingReportCompanyScope(filter)
	if err != nil {
		return nil, err
	}
	effectiveUserId := filter.UserId
	if effectiveUserId <= 0 && filter.CompanyId > 0 && includeUsers {
		var company Company
		if err := DB.Unscoped().Select("id", "owner_user_id").First(&company, filter.CompanyId).Error; err == nil {
			effectiveUserId = company.OwnerUserId
		}
	}

	var ledgers []*BalanceLedger
	if includeUsers || includeCompanies {
		ledgers, err = billingReportLoadLedgers(filter, effectiveUserId, companyScope)
		if err != nil {
			return nil, err
		}
	}
	var consumptions []*BusinessConsumption
	if includeCompanies {
		consumptions, err = billingReportLoadConsumptions(filter, companyScope)
		if err != nil {
			return nil, err
		}
	}
	var logs []*Log
	if includeUsers || includeChannels {
		logs, err = billingReportLoadLogs(filter, effectiveUserId)
		if err != nil {
			return nil, err
		}
	}

	userIds := map[int]struct{}{}
	for _, ledger := range ledgers {
		if ledger.UserId > 0 {
			userIds[ledger.UserId] = struct{}{}
		}
	}
	for _, log := range logs {
		if log.UserId > 0 {
			userIds[log.UserId] = struct{}{}
		}
	}
	if includeUsers && effectiveUserId > 0 && filter.UserId > 0 {
		userIds[effectiveUserId] = struct{}{}
	}
	companyIds := map[int]struct{}{}
	for _, consumption := range consumptions {
		if consumption.CompanyId > 0 {
			companyIds[consumption.CompanyId] = struct{}{}
		}
	}
	for _, ledger := range ledgers {
		if ledger.CompanyId > 0 && billingReportInCompanyScope(ledger.CompanyId, companyScope) {
			companyIds[ledger.CompanyId] = struct{}{}
		}
	}
	if includeCompanies && companyScope != nil {
		if filter.CompanyId > 0 {
			companyIds[filter.CompanyId] = struct{}{}
		} else {
			for _, id := range companyScope {
				companyIds[id] = struct{}{}
			}
		}
	}
	var vouchers []*UserVoucher
	var voucherRevokes []*VoucherRedemption
	if includeCompanies {
		voucherCompanyIds, err := billingReportLoadVoucherCompanyIds(filter, companyScope)
		if err != nil {
			return nil, err
		}
		for _, id := range voucherCompanyIds {
			companyIds[id] = struct{}{}
		}
		allCompanyIds := billingReportSortedKeys(companyIds)
		vouchers, err = billingReportLoadVouchers(allCompanyIds, filter.EndAt)
		if err != nil {
			return nil, err
		}
		revokes, err := billingReportLoadVoucherRevokes(allCompanyIds, filter.EndAt)
		if err != nil {
			return nil, err
		}
		voucherRevokes = revokes
	}
	channelIds := map[int]struct{}{}
	for _, log := range logs {
		if log.ChannelId > 0 {
			channelIds[log.ChannelId] = struct{}{}
		}
	}
	if includeChannels && filter.ChannelId > 0 {
		channelIds[filter.ChannelId] = struct{}{}
	}

	metadata, err := billingReportLoadMetadata(
		billingReportSortedKeys(userIds),
		billingReportSortedKeys(companyIds),
		consumptions,
		billingReportSortedKeys(channelIds),
	)
	if err != nil {
		return nil, err
	}

	if includeUsers {
		ledgersByUser := map[int][]*BalanceLedger{}
		for _, ledger := range ledgers {
			if billingReportSkipLedger(ledger) {
				continue
			}
			ledgersByUser[ledger.UserId] = append(ledgersByUser[ledger.UserId], ledger)
		}
		logsByUser := map[int][]*Log{}
		for _, log := range logs {
			logsByUser[log.UserId] = append(logsByUser[log.UserId], log)
		}
		for _, userId := range billingReportSortedKeys(userIds) {
			bill, err := billingReportBuildUserBill(userId, metadata.users[userId], filter, ledgersByUser[userId], logsByUser[userId])
			if err != nil {
				return nil, err
			}
			report.Users = append(report.Users, bill)
		}
	}
	if includeCompanies {
		ledgersByCompany := map[int][]*BalanceLedger{}
		for _, ledger := range ledgers {
			if billingReportSkipLedger(ledger) || ledger.CompanyId <= 0 {
				continue
			}
			if !billingReportInCompanyScope(ledger.CompanyId, companyScope) {
				continue
			}
			ledgersByCompany[ledger.CompanyId] = append(ledgersByCompany[ledger.CompanyId], ledger)
		}
		consumptionsByCompany := map[int][]*BusinessConsumption{}
		for _, consumption := range consumptions {
			consumptionsByCompany[consumption.CompanyId] = append(consumptionsByCompany[consumption.CompanyId], consumption)
		}
		vouchersByCompany := map[int][]*UserVoucher{}
		for _, voucher := range vouchers {
			vouchersByCompany[voucher.CompanyId] = append(vouchersByCompany[voucher.CompanyId], voucher)
		}
		voucherRevokesByCompany := map[int][]*VoucherRedemption{}
		for _, revoke := range voucherRevokes {
			voucherRevokesByCompany[revoke.CompanyId] = append(voucherRevokesByCompany[revoke.CompanyId], revoke)
		}
		for _, companyId := range billingReportSortedKeys(companyIds) {
			if !billingReportInCompanyScope(companyId, companyScope) {
				continue
			}
			bill, err := billingReportBuildCompanyBill(
				companyId,
				metadata,
				filter,
				ledgersByCompany[companyId],
				consumptionsByCompany[companyId],
				vouchersByCompany[companyId],
				voucherRevokesByCompany[companyId],
			)
			if err != nil {
				return nil, err
			}
			report.Companies = append(report.Companies, bill)
		}
	}
	if includeChannels {
		logsByChannel := map[int][]*Log{}
		for _, log := range logs {
			if log.ChannelId <= 0 {
				continue
			}
			if filter.ChannelId > 0 && log.ChannelId != filter.ChannelId {
				continue
			}
			logsByChannel[log.ChannelId] = append(logsByChannel[log.ChannelId], log)
		}
		for _, channelId := range billingReportSortedKeys(channelIds) {
			if filter.ChannelId > 0 && channelId != filter.ChannelId {
				continue
			}
			report.Channels = append(report.Channels, billingReportBuildChannelBill(channelId, metadata.channels[channelId], logsByChannel[channelId]))
		}
	}
	return report, nil
}

func billingReportCompanyScope(filter BillingReportFilter) ([]int, error) {
	if filter.CompanyId > 0 {
		return []int{filter.CompanyId}, nil
	}
	if filter.OwnerUserId <= 0 {
		return nil, nil
	}
	ids := make([]int, 0)
	if err := DB.Model(&Company{}).Where("owner_user_id = ?", filter.OwnerUserId).Order("id asc").Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

func billingReportInCompanyScope(companyId int, scope []int) bool {
	if scope == nil {
		return true
	}
	for _, id := range scope {
		if id == companyId {
			return true
		}
	}
	return false
}

func billingReportLoadLedgers(filter BillingReportFilter, effectiveUserId int, companyScope []int) ([]*BalanceLedger, error) {
	query := DB.Model(&BalanceLedger{}).Where("created_at >= ? AND created_at < ?", filter.StartAt, filter.EndAt)
	if effectiveUserId > 0 {
		query = query.Where("user_id = ?", effectiveUserId)
	} else if companyScope != nil {
		if len(companyScope) == 0 {
			return []*BalanceLedger{}, nil
		}
		query = query.Where("company_id IN ?", companyScope)
	}
	ledgers := make([]*BalanceLedger, 0)
	if err := query.Order("id asc").Limit(BillingReportMaxRows + 1).Find(&ledgers).Error; err != nil {
		return nil, err
	}
	if len(ledgers) > BillingReportMaxRows {
		return nil, ErrBillingReportTooLarge
	}
	return ledgers, nil
}

func billingReportLoadConsumptions(filter BillingReportFilter, companyScope []int) ([]*BusinessConsumption, error) {
	query := DB.Model(&BusinessConsumption{}).Where("created_at >= ? AND created_at < ?", filter.StartAt, filter.EndAt)
	if filter.UserId > 0 {
		query = query.Where("user_id = ?", filter.UserId)
	}
	if companyScope != nil {
		if len(companyScope) == 0 {
			return []*BusinessConsumption{}, nil
		}
		query = query.Where("company_id IN ?", companyScope)
	}
	if filter.ChannelId > 0 {
		query = query.Where("channel_id = ?", filter.ChannelId)
	}
	records := make([]*BusinessConsumption, 0)
	if err := query.Order("id asc").Limit(BillingReportMaxRows + 1).Find(&records).Error; err != nil {
		return nil, err
	}
	if len(records) > BillingReportMaxRows {
		return nil, ErrBillingReportTooLarge
	}
	return records, nil
}

func billingReportLoadLogs(filter BillingReportFilter, effectiveUserId int) ([]*Log, error) {
	if LOG_DB == nil {
		return []*Log{}, nil
	}
	query := LOG_DB.Model(&Log{}).
		Where("created_at >= ? AND created_at < ? AND type IN ?", filter.StartAt, filter.EndAt, []int{LogTypeConsume, LogTypeRefund})
	if effectiveUserId > 0 {
		query = query.Where("user_id = ?", effectiveUserId)
	}
	if filter.ChannelId > 0 {
		query = query.Where("channel_id = ?", filter.ChannelId)
	}
	logs := make([]*Log, 0)
	if err := query.Order("id asc").Limit(BillingReportMaxRows + 1).Find(&logs).Error; err != nil {
		return nil, err
	}
	if len(logs) > BillingReportMaxRows {
		return nil, ErrBillingReportTooLarge
	}
	return logs, nil
}

func billingReportLoadVoucherCompanyIds(filter BillingReportFilter, companyScope []int) ([]int, error) {
	if companyScope != nil && len(companyScope) == 0 {
		return []int{}, nil
	}
	idsSet := map[int]struct{}{}
	voucherQuery := DB.Model(&UserVoucher{}).
		Where("((created_at >= ? AND created_at < ?) OR (status = ? AND expires_at >= ? AND expires_at < ?))",
			filter.StartAt, filter.EndAt, UserVoucherStatusExpired, filter.StartAt, filter.EndAt)
	if filter.UserId > 0 {
		voucherQuery = voucherQuery.Where("user_id = ?", filter.UserId)
	}
	if companyScope != nil {
		voucherQuery = voucherQuery.Where("company_id IN ?", companyScope)
	}
	voucherIds := make([]int, 0)
	if err := voucherQuery.Distinct("company_id").Pluck("company_id", &voucherIds).Error; err != nil {
		return nil, err
	}
	for _, id := range voucherIds {
		if id > 0 {
			idsSet[id] = struct{}{}
		}
	}
	revokeQuery := DB.Model(&VoucherRedemption{}).
		Where("entry_type = ? AND created_at >= ? AND created_at < ?", VoucherRedemptionRevoke, filter.StartAt, filter.EndAt)
	if filter.UserId > 0 {
		revokeQuery = revokeQuery.Where("user_id = ?", filter.UserId)
	}
	if companyScope != nil {
		revokeQuery = revokeQuery.Where("company_id IN ?", companyScope)
	}
	revokeIds := make([]int, 0)
	if err := revokeQuery.Distinct("company_id").Pluck("company_id", &revokeIds).Error; err != nil {
		return nil, err
	}
	for _, id := range revokeIds {
		if id > 0 {
			idsSet[id] = struct{}{}
		}
	}
	return billingReportSortedKeys(idsSet), nil
}

func billingReportLoadVouchers(companyIds []int, endAt int64) ([]*UserVoucher, error) {
	if len(companyIds) == 0 {
		return []*UserVoucher{}, nil
	}
	vouchers := make([]*UserVoucher, 0)
	if err := DB.Model(&UserVoucher{}).
		Where("company_id IN ? AND created_at < ?", companyIds, endAt).
		Order("id asc").
		Limit(BillingReportMaxRows + 1).
		Find(&vouchers).Error; err != nil {
		return nil, err
	}
	if len(vouchers) > BillingReportMaxRows {
		return nil, ErrBillingReportTooLarge
	}
	return vouchers, nil
}

func billingReportLoadVoucherRevokes(companyIds []int, endAt int64) ([]*VoucherRedemption, error) {
	if len(companyIds) == 0 {
		return []*VoucherRedemption{}, nil
	}
	revokes := make([]*VoucherRedemption, 0)
	if err := DB.Model(&VoucherRedemption{}).
		Where("company_id IN ? AND entry_type = ? AND created_at < ?", companyIds, VoucherRedemptionRevoke, endAt).
		Order("id asc").
		Limit(BillingReportMaxRows + 1).
		Find(&revokes).Error; err != nil {
		return nil, err
	}
	if len(revokes) > BillingReportMaxRows {
		return nil, ErrBillingReportTooLarge
	}
	return revokes, nil
}

func billingReportLoadMetadata(userIds, companyIds []int, consumptions []*BusinessConsumption, channelIds []int) (*billingReportMetadata, error) {
	meta := &billingReportMetadata{
		users:       map[int]*User{},
		companies:   map[int]*Company{},
		projects:    map[int]*BusinessProject{},
		tokens:      map[int]*Token{},
		channels:    map[int]*Channel{},
		projectKeys: map[int]string{},
	}
	needUserIds := map[int]struct{}{}
	for _, id := range userIds {
		needUserIds[id] = struct{}{}
	}
	if len(needUserIds) > 0 {
		ids := billingReportSortedKeys(needUserIds)
		users := make([]*User, 0)
		if err := DB.Unscoped().Select("id", "username", "display_name", "quota").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return nil, err
		}
		for _, user := range users {
			meta.users[user.Id] = user
		}
	}
	if len(companyIds) > 0 {
		companies := make([]*Company, 0)
		if err := DB.Unscoped().Select("id", "name", "owner_user_id").Where("id IN ?", companyIds).Order("id asc").Find(&companies).Error; err != nil {
			return nil, err
		}
		ownerIds := map[int]struct{}{}
		for _, company := range companies {
			meta.companies[company.Id] = company
			if company.OwnerUserId > 0 {
				ownerIds[company.OwnerUserId] = struct{}{}
			}
		}
		if len(ownerIds) > 0 {
			ids := billingReportSortedKeys(ownerIds)
			users := make([]*User, 0)
			if err := DB.Unscoped().Select("id", "username", "display_name", "quota").Where("id IN ?", ids).Find(&users).Error; err != nil {
				return nil, err
			}
			for _, user := range users {
				if _, exists := meta.users[user.Id]; !exists {
					meta.users[user.Id] = user
				}
			}
		}
	}
	projectIds := map[int]struct{}{}
	for _, consumption := range consumptions {
		if consumption.ProjectId > 0 {
			projectIds[consumption.ProjectId] = struct{}{}
		}
	}
	var projectIdList []int
	if len(projectIds) > 0 {
		projectIdList = billingReportSortedKeys(projectIds)
		projects := make([]*BusinessProject, 0)
		if err := DB.Unscoped().Select("id", "company_id", "name").Where("id IN ?", projectIdList).Find(&projects).Error; err != nil {
			return nil, err
		}
		for _, project := range projects {
			meta.projects[project.Id] = project
		}
		tokenIds := map[int]struct{}{}
		for _, consumption := range consumptions {
			if consumption.TokenId > 0 {
				tokenIds[consumption.TokenId] = struct{}{}
			}
		}
		tokenIdList := billingReportSortedKeys(tokenIds)
		tokens := make([]*Token, 0)
		tokenQuery := DB.Unscoped().Select("id", "name", "project_id")
		if len(tokenIdList) > 0 {
			tokenQuery = tokenQuery.Where("project_id IN ? OR id IN ?", projectIdList, tokenIdList)
		} else {
			tokenQuery = tokenQuery.Where("project_id IN ?", projectIdList)
		}
		if err := tokenQuery.Order("id asc").Find(&tokens).Error; err != nil {
			return nil, err
		}
		namesByProject := map[int][]string{}
		for _, token := range tokens {
			meta.tokens[token.Id] = token
			if token.ProjectId > 0 {
				label := token.Name
				if label == "" {
					label = fmt.Sprintf("#%d", token.Id)
				}
				namesByProject[token.ProjectId] = append(namesByProject[token.ProjectId], label)
			}
		}
		for projectId, names := range namesByProject {
			meta.projectKeys[projectId] = billingReportJoinTokenNames(names)
		}
	}
	if len(channelIds) > 0 {
		channels := make([]*Channel, 0)
		if err := DB.Select("id", "name").Where("id IN ?", channelIds).Find(&channels).Error; err != nil {
			return nil, err
		}
		for _, channel := range channels {
			meta.channels[channel.Id] = channel
		}
	}
	return meta, nil
}

func billingReportJoinTokenNames(names []string) string {
	if len(names) == 0 {
		return ""
	}
	unique := make([]string, 0, len(names))
	seen := map[string]struct{}{}
	for _, name := range names {
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		unique = append(unique, name)
	}
	result := ""
	for index, name := range unique {
		if index > 0 {
			result += ";"
		}
		result += name
	}
	return result
}

func billingReportBuildUserBill(userId int, user *User, filter BillingReportFilter, ledgers []*BalanceLedger, logs []*Log) (*BillingReportUserBill, error) {
	bill := &BillingReportUserBill{UserId: userId}
	if user != nil {
		bill.Username = user.Username
		bill.DisplayName = user.DisplayName
		if bill.DisplayName == "" {
			bill.DisplayName = user.Username
		}
	}
	drafts := make([]billingReportDraftEvent, 0, len(ledgers)+len(logs))
	for _, ledger := range ledgers {
		entryType, ok := billingReportLedgerEntryType(ledger.EntryType, ledger.FundingSource)
		if !ok {
			continue
		}
		remark := ledger.Reason
		if remark == "" {
			remark = ledger.Note
		}
		draft := billingReportDraftEvent{
			event: BillingReportEvent{
				At:     ledger.CreatedAt,
				Type:   entryType,
				Amount: int64(ledger.Amount),
				Remark: remark,
			},
			kind:     billingReportKindLedgerPlain,
			sourceId: ledger.Id,
		}
		if ledger.BalanceSnapshotAvailable {
			balanceAfter := int64(ledger.BalanceAfter)
			draft.event.BalanceAfter = balanceAfter
			draft.kind = billingReportKindLedgerSnapshot
		}
		drafts = append(drafts, draft)
	}
	for _, log := range logs {
		cashQuota := billingReportLogCashQuota(log)
		if cashQuota == 0 {
			continue
		}
		entryType := "现金消费"
		amount := -cashQuota
		if log.Type == LogTypeRefund {
			entryType = "退款"
			amount = cashQuota
		} else if cashQuota < 0 {
			entryType = "退款"
			amount = -cashQuota
		}
		drafts = append(drafts, billingReportDraftEvent{
			event: BillingReportEvent{
				At:        log.CreatedAt,
				Type:      entryType,
				ModelName: log.ModelName,
				Amount:    amount,
				Remark:    log.Content,
			},
			kind:     billingReportKindConsumption,
			sourceId: log.Id,
		})
	}
	opening, err := billingReportUserOpeningBalance(userId, filter.StartAt)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(drafts, func(i, j int) bool {
		if drafts[i].event.At != drafts[j].event.At {
			return drafts[i].event.At < drafts[j].event.At
		}
		if drafts[i].kind != drafts[j].kind {
			return drafts[i].kind < drafts[j].kind
		}
		return drafts[i].sourceId < drafts[j].sourceId
	})
	running := opening
	for index := range drafts {
		draft := &drafts[index]
		if draft.kind == billingReportKindLedgerSnapshot {
			running = draft.event.BalanceAfter
		} else {
			running += draft.event.Amount
			draft.event.BalanceAfter = running
		}
		if draft.kind == billingReportKindLedgerSnapshot {
			draft.event.BalanceAfter = running
		}
		switch draft.event.Type {
		case "现金消费", "兑换码消费", "退款":
			bill.TotalConsumption -= draft.event.Amount
		}
		bill.Events = append(bill.Events, draft.event)
	}
	bill.ClosingBalance = running
	return bill, nil
}

func billingReportBuildCompanyBill(companyId int, meta *billingReportMetadata, filter BillingReportFilter, ledgers []*BalanceLedger, consumptions []*BusinessConsumption, vouchers []*UserVoucher, voucherRevokes []*VoucherRedemption) (*BillingReportCompanyBill, error) {
	bill := &BillingReportCompanyBill{CompanyId: companyId}
	if company := meta.companies[companyId]; company != nil {
		bill.CompanyName = company.Name
		bill.OwnerUserId = company.OwnerUserId
		if owner := meta.users[company.OwnerUserId]; owner != nil {
			bill.OwnerUsername = owner.Username
		}
	}
	drafts := make([]billingReportDraftEvent, 0, len(ledgers)+len(consumptions)*2+len(vouchers)+len(voucherRevokes))
	for _, ledger := range ledgers {
		entryType, ok := billingReportLedgerEntryType(ledger.EntryType, ledger.FundingSource)
		if !ok {
			continue
		}
		remark := ledger.Reason
		if remark == "" {
			remark = ledger.Note
		}
		draft := billingReportDraftEvent{
			event: BillingReportEvent{
				At:     ledger.CreatedAt,
				Type:   entryType,
				Amount: int64(ledger.Amount),
				Remark: remark,
			},
			kind:     billingReportKindLedgerPlain,
			sourceId: ledger.Id,
		}
		if ledger.BalanceSnapshotAvailable {
			draft.event.BalanceAfter = int64(ledger.BalanceAfter)
			draft.kind = billingReportKindLedgerSnapshot
		}
		drafts = append(drafts, draft)
	}
	for _, consumption := range consumptions {
		projectName := ""
		if project := meta.projects[consumption.ProjectId]; project != nil {
			projectName = project.Name
		}
		tokenNames := meta.projectKeys[consumption.ProjectId]
		if tokenNames == "" {
			if token := meta.tokens[consumption.TokenId]; token != nil {
				if token.Name != "" {
					tokenNames = token.Name
				} else {
					tokenNames = fmt.Sprintf("#%d", token.Id)
				}
			}
		}
		paidQuota := int64(consumption.PaidQuota)
		if paidQuota != 0 {
			entryType := "现金消费"
			if paidQuota < 0 {
				entryType = "退款"
			}
			drafts = append(drafts, billingReportDraftEvent{
				event: BillingReportEvent{
					At:          consumption.CreatedAt,
					Type:        entryType,
					ModelName:   consumption.ModelName,
					ProjectName: projectName,
					TokenNames:  tokenNames,
					Amount:      -paidQuota,
				},
				kind:     billingReportKindConsumption,
				sourceId: consumption.Id,
			})
			bill.TotalConsumption += paidQuota
		}
		voucherQuota := int64(consumption.VoucherQuota)
		if voucherQuota != 0 {
			entryType := "代金券消费"
			if voucherQuota < 0 {
				entryType = "退款"
			}
			drafts = append(drafts, billingReportDraftEvent{
				event: BillingReportEvent{
					At:            consumption.CreatedAt,
					Type:          entryType,
					ModelName:     consumption.ModelName,
					ProjectName:   projectName,
					TokenNames:    tokenNames,
					VoucherAmount: -voucherQuota,
				},
				kind:     billingReportKindConsumption,
				sourceId: consumption.Id,
			})
			bill.VoucherConsumption += voucherQuota
		}
	}
	for _, voucher := range vouchers {
		if voucher.CreatedAt >= filter.StartAt && voucher.CreatedAt < filter.EndAt {
			drafts = append(drafts, billingReportDraftEvent{
				event: BillingReportEvent{
					At:            voucher.CreatedAt,
					Type:          "代金券充值",
					VoucherAmount: int64(voucher.AmountQuota),
					Remark:        fmt.Sprintf("代金券#%d", voucher.Id),
				},
				kind:     billingReportKindVoucherGrant,
				sourceId: voucher.Id,
			})
		}
		if voucher.Status == UserVoucherStatusExpired && voucher.ExpiresAt >= filter.StartAt && voucher.ExpiresAt < filter.EndAt && voucher.RemainingQuota > 0 {
			drafts = append(drafts, billingReportDraftEvent{
				event: BillingReportEvent{
					At:            voucher.ExpiresAt,
					Type:          "余额调整",
					VoucherAmount: -int64(voucher.RemainingQuota),
					Remark:        fmt.Sprintf("代金券#%d 过期", voucher.Id),
				},
				kind:     billingReportKindVoucherGrant,
				sourceId: voucher.Id,
			})
		}
	}
	for _, revoke := range voucherRevokes {
		if revoke.CreatedAt < filter.StartAt || revoke.CreatedAt >= filter.EndAt || revoke.Quota == 0 {
			continue
		}
		drafts = append(drafts, billingReportDraftEvent{
			event: BillingReportEvent{
				At:            revoke.CreatedAt,
				Type:          "余额调整",
				VoucherAmount: int64(revoke.Quota),
				Remark:        fmt.Sprintf("代金券#%d 作废", revoke.UserVoucherId),
			},
			kind:     billingReportKindVoucherGrant,
			sourceId: revoke.Id,
		})
	}
	openingCash, err := billingReportCompanyOpeningBalance(companyId, filter.StartAt)
	if err != nil {
		return nil, err
	}
	openingVoucher, err := billingReportCompanyVoucherOpeningBalance(companyId, filter.StartAt)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(drafts, func(i, j int) bool {
		if drafts[i].event.At != drafts[j].event.At {
			return drafts[i].event.At < drafts[j].event.At
		}
		if drafts[i].kind != drafts[j].kind {
			return drafts[i].kind < drafts[j].kind
		}
		return drafts[i].sourceId < drafts[j].sourceId
	})
	runningCash := openingCash
	runningVoucher := openingVoucher
	for index := range drafts {
		draft := &drafts[index]
		if draft.kind == billingReportKindLedgerSnapshot {
			runningCash = draft.event.BalanceAfter
		} else {
			runningCash += draft.event.Amount
		}
		runningVoucher += draft.event.VoucherAmount
		draft.event.BalanceAfter = runningCash
		draft.event.VoucherBalanceAfter = runningVoucher
		bill.Events = append(bill.Events, draft.event)
	}
	bill.ClosingBalance = runningCash
	bill.VoucherBalance = runningVoucher
	return bill, nil
}

func billingReportBuildChannelBill(channelId int, channel *Channel, logs []*Log) *BillingReportChannelBill {
	bill := &BillingReportChannelBill{ChannelId: channelId}
	if channel != nil && channel.Name != "" {
		bill.ChannelName = channel.Name
	} else {
		bill.ChannelName = fmt.Sprintf("渠道%d", channelId)
	}
	drafts := make([]billingReportDraftEvent, 0, len(logs))
	for _, log := range logs {
		amount := int64(log.Quota)
		if log.Type == LogTypeRefund {
			amount = -amount
		}
		if amount == 0 {
			continue
		}
		drafts = append(drafts, billingReportDraftEvent{
			event: BillingReportEvent{
				At:        log.CreatedAt,
				Type:      "渠道消费",
				ModelName: log.ModelName,
				Amount:    amount,
				Remark:    log.Content,
			},
			kind:     billingReportKindConsumption,
			sourceId: log.Id,
		})
		bill.TotalConsumption += amount
	}
	sort.SliceStable(drafts, func(i, j int) bool {
		if drafts[i].event.At != drafts[j].event.At {
			return drafts[i].event.At < drafts[j].event.At
		}
		return drafts[i].sourceId < drafts[j].sourceId
	})
	for _, draft := range drafts {
		bill.Events = append(bill.Events, draft.event)
	}
	return bill
}

func billingReportSkipLedger(ledger *BalanceLedger) bool {
	if ledger == nil {
		return true
	}
	if ledger.ReferenceType == "business_consumption" {
		return true
	}
	return ledger.EntryType == LedgerEntryConsumption || ledger.EntryType == LedgerEntryConsumptionRefund
}

func billingReportLedgerEntryType(entryType, fundingSource string) (string, bool) {
	switch entryType {
	case LedgerEntryTopUp:
		if fundingSource == WalletCreditSourceRedemptionCode {
			return "兑换码充值", true
		}
		return "现金充值", true
	case LedgerEntryManualCredit, LedgerEntryManualDebit, LedgerEntryCompensation, LedgerEntryOpening, LedgerEntryFreeze, LedgerEntryUnfreeze:
		return "余额调整", true
	default:
		return "", false
	}
}

func billingReportLogCashQuota(log *Log) int64 {
	if log == nil {
		return 0
	}
	quota := int64(log.Quota)
	if log.Other == "" {
		return quota
	}
	other, err := common.StrToMap(log.Other)
	if err != nil {
		return quota
	}
	if value, ok := billingReportMapInt64(other["cash_quota"]); ok {
		return value
	}
	if voucher, ok := billingReportMapInt64(other["voucher_quota"]); ok && voucher > 0 && voucher <= quota {
		return quota - voucher
	}
	return quota
}

func billingReportMapInt64(value interface{}) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case int64:
		return typed, true
	case int:
		return int64(typed), true
	default:
		return 0, false
	}
}

func billingReportUserOpeningBalance(userId int, startAt int64) (int64, error) {
	if userId <= 0 {
		return 0, nil
	}
	var snapshot BalanceLedger
	err := DB.Where("user_id = ? AND balance_snapshot_available = ? AND created_at < ?", userId, true, startAt).
		Order("created_at desc, id desc").
		First(&snapshot).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	opening := int64(snapshot.BalanceAfter)
	netCashDelta, err := billingReportLogNetCashDeltaBetween(userId, snapshot.CreatedAt, startAt)
	if err != nil {
		return 0, err
	}
	return opening + netCashDelta, nil
}

// billingReportLogNetCashDeltaBetween reconstructs wallet movement after the
// latest snapshot and before the report period. It uses the same cash split as
// the detail rows so voucher-covered consumption does not distort the opening
// balance of accounts that had enterprise usage before the period.
func billingReportLogNetCashDeltaBetween(userId int, after, before int64) (int64, error) {
	if LOG_DB == nil || userId <= 0 || before <= after {
		return 0, nil
	}
	logs := make([]*Log, 0)
	if err := LOG_DB.Model(&Log{}).
		Where("user_id = ? AND created_at > ? AND created_at < ? AND type IN ?", userId, after, before, []int{LogTypeConsume, LogTypeRefund}).
		Order("id asc").
		Limit(BillingReportMaxRows + 1).
		Find(&logs).Error; err != nil {
		return 0, err
	}
	if len(logs) > BillingReportMaxRows {
		return 0, ErrBillingReportTooLarge
	}
	var delta int64
	for _, log := range logs {
		cashQuota := billingReportLogCashQuota(log)
		if cashQuota == 0 {
			continue
		}
		if log.Type == LogTypeRefund {
			delta += cashQuota
		} else {
			delta -= cashQuota
		}
	}
	return delta, nil
}

func billingReportCompanyOpeningBalance(companyId int, startAt int64) (int64, error) {
	if companyId <= 0 {
		return 0, nil
	}
	var snapshot BalanceLedger
	err := DB.Where("company_id = ? AND balance_snapshot_available = ? AND created_at < ?", companyId, true, startAt).
		Order("created_at desc, id desc").
		First(&snapshot).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	opening := int64(snapshot.BalanceAfter)
	var paidSum int64
	if err := DB.Model(&BusinessConsumption{}).
		Select("COALESCE(SUM(paid_quota), 0)").
		Where("company_id = ? AND created_at > ? AND created_at < ?", companyId, snapshot.CreatedAt, startAt).
		Scan(&paidSum).Error; err != nil {
		return 0, err
	}
	return opening - paidSum, nil
}

func billingReportCompanyVoucherOpeningBalance(companyId int, startAt int64) (int64, error) {
	if companyId <= 0 {
		return 0, nil
	}
	var granted, consumed, revoked, expired int64
	if err := DB.Model(&UserVoucher{}).
		Select("COALESCE(SUM(amount_quota), 0)").
		Where("company_id = ? AND created_at < ?", companyId, startAt).
		Scan(&granted).Error; err != nil {
		return 0, err
	}
	if err := DB.Model(&BusinessConsumption{}).
		Select("COALESCE(SUM(voucher_quota), 0)").
		Where("company_id = ? AND created_at < ?", companyId, startAt).
		Scan(&consumed).Error; err != nil {
		return 0, err
	}
	if err := DB.Model(&VoucherRedemption{}).
		Select("COALESCE(SUM(quota), 0)").
		Where("company_id = ? AND entry_type = ? AND created_at < ?", companyId, VoucherRedemptionRevoke, startAt).
		Scan(&revoked).Error; err != nil {
		return 0, err
	}
	if err := DB.Model(&UserVoucher{}).
		Select("COALESCE(SUM(remaining_quota), 0)").
		Where("company_id = ? AND status = ? AND expires_at < ?", companyId, UserVoucherStatusExpired, startAt).
		Scan(&expired).Error; err != nil {
		return 0, err
	}
	return granted - consumed + revoked - expired, nil
}

func billingReportSortedKeys(set map[int]struct{}) []int {
	keys := make([]int, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Ints(keys)
	return keys
}

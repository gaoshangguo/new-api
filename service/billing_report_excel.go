package service

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"
	"unicode/utf16"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/xuri/excelize/v2"
)

const (
	billingReportSheetUserSummary       = "用户账单汇总表"
	billingReportSheetUserDetail        = "用户账单明细表"
	billingReportSheetCompanySummary    = "企业客户账单汇总表"
	billingReportSheetCompanyDetail     = "企业客户账单明细表"
	billingReportSheetChannelSummary    = "上游渠道账单汇总表"
	billingReportSheetChannelDetail     = "上游渠道账单明细表"
	billingReportUserTypeNotes          = "现金充值\n兑换码充值\n现金消费\n兑换码消费\n退款\n余额调整"
	billingReportUserAmountPositiveNote = "+整数为充值或核销兑换码\n模型名称为空"
	billingReportUserAmountNegativeNote = "-负数为调用任务消费\n需要有模型名称"
	billingReportCompanyTypeNotes       = "现金充值\n兑换码充值\n代金券充值\n现金消费\n兑换码消费\n代金券消费\n退款\n余额调整"
	billingReportCompanyKeysNote        = "一个项目有可能绑定多个key，以分号;分割"
)

type billingReportStyles struct {
	title  int
	center int
	wrap   int
	money  int
}

// BuildBillingReportExcel produces the FoxMaas workbook described by
// docs/website/FoxMaas账单报表.xlsx. Sheet order follows the template:
// user summary/detail, enterprise customer summary/detail, upstream channel
// summary/detail. Selected reports narrow the workbook to their sheet pairs.
func BuildBillingReportExcel(report *model.BillingReport, reports []string) ([]byte, error) {
	if report == nil {
		return nil, errors.New("billing report is required")
	}
	includeUser := model.BillingReportIncludes(reports, model.BillingReportTypeUser)
	includeCompany := model.BillingReportIncludes(reports, model.BillingReportTypeCompany)
	includeChannel := model.BillingReportIncludes(reports, model.BillingReportTypeChannel)
	if !includeUser && !includeCompany && !includeChannel {
		return nil, errors.New("at least one billing report is required")
	}
	factor, err := billingReportCurrencyFactor()
	if err != nil {
		return nil, err
	}
	f := excelize.NewFile()
	defer f.Close()
	styles, err := billingReportCreateStyles(f)
	if err != nil {
		return nil, err
	}
	firstSheet := ""
	createSheet := func(name string) (string, error) {
		if firstSheet == "" {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				return "", err
			}
			firstSheet = name
			return name, nil
		}
		if _, err := f.NewSheet(name); err != nil {
			return "", err
		}
		return name, nil
	}
	if includeUser {
		sheet, err := createSheet(billingReportSheetUserSummary)
		if err != nil {
			return nil, err
		}
		if err := billingReportWriteUserSummary(f, sheet, report, factor, styles); err != nil {
			return nil, err
		}
		sheet, err = createSheet(billingReportSheetUserDetail)
		if err != nil {
			return nil, err
		}
		if err := billingReportWriteUserDetail(f, sheet, report, factor, styles); err != nil {
			return nil, err
		}
	}
	if includeCompany {
		sheet, err := createSheet(billingReportSheetCompanySummary)
		if err != nil {
			return nil, err
		}
		if err := billingReportWriteCompanySummary(f, sheet, report, factor, styles); err != nil {
			return nil, err
		}
		sheet, err = createSheet(billingReportSheetCompanyDetail)
		if err != nil {
			return nil, err
		}
		if err := billingReportWriteCompanyDetail(f, sheet, report, factor, styles); err != nil {
			return nil, err
		}
	}
	if includeChannel {
		sheet, err := createSheet(billingReportSheetChannelSummary)
		if err != nil {
			return nil, err
		}
		if err := billingReportWriteChannelSummary(f, sheet, report, factor, styles); err != nil {
			return nil, err
		}
		sheet, err = createSheet(billingReportSheetChannelDetail)
		if err != nil {
			return nil, err
		}
		if err := billingReportWriteChannelDetail(f, sheet, report, factor, styles); err != nil {
			return nil, err
		}
	}
	buffer, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func billingReportCurrencyFactor() (float64, error) {
	if !operation_setting.IsCurrencyDisplay() {
		return 1, nil
	}
	rate := operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)
	if common.QuotaPerUnit <= 0 || math.IsNaN(common.QuotaPerUnit) || math.IsInf(common.QuotaPerUnit, 0) || rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return 0, fmt.Errorf("invalid quota display configuration")
	}
	return rate / common.QuotaPerUnit, nil
}

func billingReportCreateStyles(f *excelize.File) (billingReportStyles, error) {
	title, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "等线", Size: 10},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return billingReportStyles{}, err
	}
	center, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "等线", Size: 10},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})
	if err != nil {
		return billingReportStyles{}, err
	}
	wrap, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Family: "等线", Size: 10},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true},
	})
	if err != nil {
		return billingReportStyles{}, err
	}
	money, err := f.NewStyle(&excelize.Style{
		Font:   &excelize.Font{Family: "等线", Size: 10},
		NumFmt: 4,
	})
	if err != nil {
		return billingReportStyles{}, err
	}
	return billingReportStyles{title: title, center: center, wrap: wrap, money: money}, nil
}

func billingReportPeriodLabel(report *model.BillingReport) string {
	start := time.Unix(report.PeriodStart, 0).In(time.Local).Format("20060102")
	endUnix := report.PeriodEnd - 1
	if endUnix < report.PeriodStart {
		endUnix = report.PeriodStart
	}
	end := time.Unix(endUnix, 0).In(time.Local).Format("20060102")
	return start + "-" + end
}

func billingReportAmount(quota int64, factor float64) float64 {
	return float64(quota) * factor
}

func billingReportCellText(value string) (string, error) {
	units := 0
	for _, r := range value {
		units += utf16.RuneLen(r)
	}
	if units > excelize.TotalCellChars {
		return "", fmt.Errorf("billing report cell exceeds Excel's text limit")
	}
	return value, nil
}

func billingReportSetCell(f *excelize.File, sheet, cell string, value interface{}, style int) error {
	if text, ok := value.(string); ok {
		safe, err := billingReportCellText(text)
		if err != nil {
			return err
		}
		if err := f.SetCellValue(sheet, cell, safe); err != nil {
			return err
		}
	} else if err := f.SetCellValue(sheet, cell, value); err != nil {
		return err
	}
	if style != 0 {
		return f.SetCellStyle(sheet, cell, cell, style)
	}
	return nil
}

func billingReportMergeTitle(f *excelize.File, sheet string, row, lastColumn int, title string, style int) error {
	cell, err := excelize.CoordinatesToCellName(1, row)
	if err != nil {
		return err
	}
	endCell, err := excelize.CoordinatesToCellName(lastColumn, row)
	if err != nil {
		return err
	}
	if err := billingReportSetCell(f, sheet, cell, title, style); err != nil {
		return err
	}
	if err := f.MergeCell(sheet, cell, endCell); err != nil {
		return err
	}
	return f.SetRowHeight(sheet, row, 28)
}

func billingReportSetRow(f *excelize.File, sheet string, row int, values []interface{}, style int) error {
	for index, value := range values {
		if value == nil {
			continue
		}
		cell, err := excelize.CoordinatesToCellName(index+1, row)
		if err != nil {
			return err
		}
		if err := billingReportSetCell(f, sheet, cell, value, style); err != nil {
			return err
		}
	}
	return nil
}

func billingReportDateNumber(unix int64) int {
	date, _ := strconv.Atoi(time.Unix(unix, 0).In(time.Local).Format("20060102"))
	return date
}

func billingReportWriteUserSummary(f *excelize.File, sheet string, report *model.BillingReport, factor float64, styles billingReportStyles) error {
	if err := f.SetColWidth(sheet, "A", "G", 14); err != nil {
		return err
	}
	for col, width := range map[string]float64{"A": 7.5, "B": 10.4, "C": 18, "D": 19.8, "E": 20.5, "F": 14, "G": 12} {
		if err := f.SetColWidth(sheet, col, col, width); err != nil {
			return err
		}
	}
	if err := billingReportMergeTitle(f, sheet, 1, 7, "FoxMaas用户账单汇总表", styles.title); err != nil {
		return err
	}
	headers := []interface{}{"序号", "用户ID", "用户名称", "账单起止日期", "账户实际消费金额", "账户余额", "明细"}
	if err := billingReportSetRow(f, sheet, 2, headers, styles.center); err != nil {
		return err
	}
	period := billingReportPeriodLabel(report)
	for index, bill := range report.Users {
		row := index + 3
		values := []interface{}{
			index + 1,
			bill.UserId,
			bill.DisplayName,
			period,
			billingReportAmount(bill.TotalConsumption, factor),
			billingReportAmount(bill.ClosingBalance, factor),
			"查看明细",
		}
		for colIndex, value := range values {
			cell, _ := excelize.CoordinatesToCellName(colIndex+1, row)
			style := styles.center
			if colIndex == 4 || colIndex == 5 {
				style = styles.money
			}
			if err := billingReportSetCell(f, sheet, cell, value, style); err != nil {
				return err
			}
		}
	}
	totalRow := len(report.Users) + 3
	if err := billingReportSetCell(f, sheet, fmt.Sprintf("A%d", totalRow), "合                          计", styles.center); err != nil {
		return err
	}
	if err := f.MergeCell(sheet, fmt.Sprintf("A%d", totalRow), fmt.Sprintf("D%d", totalRow)); err != nil {
		return err
	}
	if len(report.Users) > 0 {
		if err := f.SetCellFormula(sheet, fmt.Sprintf("E%d", totalRow), fmt.Sprintf("SUM(E3:E%d)", totalRow-1)); err != nil {
			return err
		}
	} else if err := billingReportSetCell(f, sheet, fmt.Sprintf("E%d", totalRow), 0, styles.money); err != nil {
		return err
	}
	return f.SetCellStyle(sheet, fmt.Sprintf("E%d", totalRow), fmt.Sprintf("E%d", totalRow), styles.money)
}

func billingReportWriteUserDetail(f *excelize.File, sheet string, report *model.BillingReport, factor float64, styles billingReportStyles) error {
	for col, width := range map[string]float64{"A": 7.5, "B": 14.3, "C": 18, "D": 22, "E": 16.7, "F": 17.6, "G": 20} {
		if err := f.SetColWidth(sheet, col, col, width); err != nil {
			return err
		}
	}
	period := billingReportPeriodLabel(report)
	bills := report.Users
	if len(bills) == 0 {
		bills = []*model.BillingReportUserBill{{}}
	}
	row := 1
	for _, bill := range bills {
		if err := billingReportMergeTitle(f, sheet, row, 7, "FoxMaas用户账单明细表", styles.title); err != nil {
			return err
		}
		row++
		meta := []struct {
			col   int
			value interface{}
		}{
			{1, "用户ID"}, {3, bill.UserId}, {4, "用户名称"}, {5, bill.DisplayName}, {6, "账单起止日期"}, {7, period},
		}
		for _, item := range meta {
			cell, _ := excelize.CoordinatesToCellName(item.col, row)
			if err := billingReportSetCell(f, sheet, cell, item.value, styles.center); err != nil {
				return err
			}
		}
		if err := f.SetRowHeight(sheet, row, 28); err != nil {
			return err
		}
		row++
		headers := []interface{}{"序号", "日期", "消费类型", "模型名称", "账户实际消费金额", "账户余额", "备注"}
		if err := billingReportSetRow(f, sheet, row, headers, styles.center); err != nil {
			return err
		}
		row++
		if err := billingReportSetCell(f, sheet, fmt.Sprintf("C%d", row), billingReportUserTypeNotes, styles.wrap); err != nil {
			return err
		}
		if err := billingReportSetCell(f, sheet, fmt.Sprintf("E%d", row), billingReportUserAmountPositiveNote, styles.wrap); err != nil {
			return err
		}
		if err := f.SetRowHeight(sheet, row, 90); err != nil {
			return err
		}
		row++
		if err := billingReportSetCell(f, sheet, fmt.Sprintf("E%d", row), billingReportUserAmountNegativeNote, styles.wrap); err != nil {
			return err
		}
		if err := f.SetRowHeight(sheet, row, 40); err != nil {
			return err
		}
		row++
		prevBalance := int64(0)
		prevAmountSet := false
		for index, event := range bill.Events {
			dataRow := row + index
			if err := billingReportSetCell(f, sheet, fmt.Sprintf("A%d", dataRow), index+1, styles.center); err != nil {
				return err
			}
			if err := billingReportSetCell(f, sheet, fmt.Sprintf("B%d", dataRow), billingReportDateNumber(event.At), styles.center); err != nil {
				return err
			}
			if err := billingReportSetCell(f, sheet, fmt.Sprintf("C%d", dataRow), event.Type, styles.center); err != nil {
				return err
			}
			if err := billingReportSetCell(f, sheet, fmt.Sprintf("D%d", dataRow), event.ModelName, styles.center); err != nil {
				return err
			}
			if err := billingReportSetCell(f, sheet, fmt.Sprintf("E%d", dataRow), billingReportAmount(event.Amount, factor), styles.money); err != nil {
				return err
			}
			if prevAmountSet && prevBalance+event.Amount == event.BalanceAfter {
				if err := f.SetCellFormula(sheet, fmt.Sprintf("F%d", dataRow), fmt.Sprintf("F%d+E%d", dataRow-1, dataRow)); err != nil {
					return err
				}
				if err := f.SetCellStyle(sheet, fmt.Sprintf("F%d", dataRow), fmt.Sprintf("F%d", dataRow), styles.money); err != nil {
					return err
				}
			} else if err := billingReportSetCell(f, sheet, fmt.Sprintf("F%d", dataRow), billingReportAmount(event.BalanceAfter, factor), styles.money); err != nil {
				return err
			}
			if err := billingReportSetCell(f, sheet, fmt.Sprintf("G%d", dataRow), event.Remark, styles.center); err != nil {
				return err
			}
			prevBalance = event.BalanceAfter
			prevAmountSet = true
		}
		row += len(bill.Events)
		row++
	}
	return nil
}

func billingReportWriteCompanySummary(f *excelize.File, sheet string, report *model.BillingReport, factor float64, styles billingReportStyles) error {
	for col, width := range map[string]float64{"A": 7.5, "B": 10.4, "C": 20, "D": 24, "E": 19.8, "F": 20.5, "G": 14, "H": 16, "I": 14, "J": 12, "K": 18} {
		if err := f.SetColWidth(sheet, col, col, width); err != nil {
			return err
		}
	}
	if err := billingReportMergeTitle(f, sheet, 1, 11, "FoxMaas企业客户账单汇总表", styles.title); err != nil {
		return err
	}
	headers := []interface{}{"序号", "企业客户ID", "企业客户名称", "企业所有者（ID/用户名）", "账单起止日期", "账户消费金额", "账户余额", "代金券消费", "代金券余额", "明细", "备注"}
	if err := billingReportSetRow(f, sheet, 2, headers, styles.center); err != nil {
		return err
	}
	period := billingReportPeriodLabel(report)
	for index, bill := range report.Companies {
		row := index + 3
		owner := ""
		if bill.OwnerUserId > 0 {
			if bill.OwnerUsername != "" {
				owner = fmt.Sprintf("%d/%s", bill.OwnerUserId, bill.OwnerUsername)
			} else {
				owner = strconv.Itoa(bill.OwnerUserId)
			}
		}
		values := []interface{}{
			index + 1,
			bill.CompanyId,
			bill.CompanyName,
			owner,
			period,
			billingReportAmount(bill.TotalConsumption, factor),
			billingReportAmount(bill.ClosingBalance, factor),
			billingReportAmount(bill.VoucherConsumption, factor),
			billingReportAmount(bill.VoucherBalance, factor),
			"查看明细",
			"",
		}
		for colIndex, value := range values {
			if value == "" && colIndex == 10 {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(colIndex+1, row)
			style := styles.center
			if colIndex >= 5 && colIndex <= 8 {
				style = styles.money
			}
			if err := billingReportSetCell(f, sheet, cell, value, style); err != nil {
				return err
			}
		}
	}
	totalRow := len(report.Companies) + 3
	if err := billingReportSetCell(f, sheet, fmt.Sprintf("A%d", totalRow), "合                          计", styles.center); err != nil {
		return err
	}
	if err := f.MergeCell(sheet, fmt.Sprintf("A%d", totalRow), fmt.Sprintf("E%d", totalRow)); err != nil {
		return err
	}
	if len(report.Companies) > 0 {
		if err := f.SetCellFormula(sheet, fmt.Sprintf("F%d", totalRow), fmt.Sprintf("SUM(F3:F%d)", totalRow-1)); err != nil {
			return err
		}
	} else if err := billingReportSetCell(f, sheet, fmt.Sprintf("F%d", totalRow), 0, styles.money); err != nil {
		return err
	}
	return f.SetCellStyle(sheet, fmt.Sprintf("F%d", totalRow), fmt.Sprintf("F%d", totalRow), styles.money)
}

func billingReportWriteCompanyDetail(f *excelize.File, sheet string, report *model.BillingReport, factor float64, styles billingReportStyles) error {
	for col, width := range map[string]float64{"A": 10.9, "B": 14.3, "C": 18, "D": 24, "E": 16, "F": 22, "G": 16.7, "H": 17.6, "I": 15, "J": 17.1, "K": 20} {
		if err := f.SetColWidth(sheet, col, col, width); err != nil {
			return err
		}
	}
	period := billingReportPeriodLabel(report)
	bills := report.Companies
	if len(bills) == 0 {
		bills = []*model.BillingReportCompanyBill{{}}
	}
	row := 1
	for _, bill := range bills {
		if err := billingReportMergeTitle(f, sheet, row, 11, "FoxMaas企业客户账单明细表", styles.title); err != nil {
			return err
		}
		row++
		meta := []struct {
			col   int
			value interface{}
		}{
			{1, "企业客户ID"}, {2, bill.CompanyId}, {6, "企业客户名称"}, {7, bill.CompanyName}, {8, "账单起止日期"}, {11, period},
		}
		for _, item := range meta {
			cell, _ := excelize.CoordinatesToCellName(item.col, row)
			if err := billingReportSetCell(f, sheet, cell, item.value, styles.center); err != nil {
				return err
			}
		}
		if err := f.SetRowHeight(sheet, row, 28); err != nil {
			return err
		}
		row++
		headers := []interface{}{"序号", "日期", "项目名称", "项目绑定密钥", "消费类型", "模型名称", "账户实际消费金额", "账户余额", "代金券消费", "代金券余额", "备注"}
		if err := billingReportSetRow(f, sheet, row, headers, styles.center); err != nil {
			return err
		}
		row++
		if err := billingReportSetCell(f, sheet, fmt.Sprintf("D%d", row), billingReportCompanyKeysNote, styles.wrap); err != nil {
			return err
		}
		if err := billingReportSetCell(f, sheet, fmt.Sprintf("E%d", row), billingReportCompanyTypeNotes, styles.wrap); err != nil {
			return err
		}
		if err := billingReportSetCell(f, sheet, fmt.Sprintf("G%d", row), billingReportUserAmountPositiveNote, styles.wrap); err != nil {
			return err
		}
		if err := f.SetRowHeight(sheet, row, 90); err != nil {
			return err
		}
		row++
		if err := billingReportSetCell(f, sheet, fmt.Sprintf("G%d", row), billingReportUserAmountNegativeNote, styles.wrap); err != nil {
			return err
		}
		if err := f.SetRowHeight(sheet, row, 40); err != nil {
			return err
		}
		row++
		prevBalance := int64(0)
		prevVoucherBalance := int64(0)
		prevSet := false
		for index, event := range bill.Events {
			dataRow := row + index
			values := []struct {
				col   string
				value interface{}
				style int
			}{
				{"A", index + 1, styles.center},
				{"B", billingReportDateNumber(event.At), styles.center},
				{"C", event.ProjectName, styles.center},
				{"D", event.TokenNames, styles.center},
				{"E", event.Type, styles.center},
				{"F", event.ModelName, styles.center},
				{"G", billingReportAmount(event.Amount, factor), styles.money},
				{"I", billingReportAmount(event.VoucherAmount, factor), styles.money},
				{"K", event.Remark, styles.center},
			}
			for _, item := range values {
				if err := billingReportSetCell(f, sheet, fmt.Sprintf("%s%d", item.col, dataRow), item.value, item.style); err != nil {
					return err
				}
			}
			if prevSet && prevBalance+event.Amount == event.BalanceAfter {
				if err := f.SetCellFormula(sheet, fmt.Sprintf("H%d", dataRow), fmt.Sprintf("H%d+G%d", dataRow-1, dataRow)); err != nil {
					return err
				}
				if err := f.SetCellStyle(sheet, fmt.Sprintf("H%d", dataRow), fmt.Sprintf("H%d", dataRow), styles.money); err != nil {
					return err
				}
			} else if err := billingReportSetCell(f, sheet, fmt.Sprintf("H%d", dataRow), billingReportAmount(event.BalanceAfter, factor), styles.money); err != nil {
				return err
			}
			if prevSet && prevVoucherBalance+event.VoucherAmount == event.VoucherBalanceAfter {
				if err := f.SetCellFormula(sheet, fmt.Sprintf("J%d", dataRow), fmt.Sprintf("J%d+I%d", dataRow-1, dataRow)); err != nil {
					return err
				}
				if err := f.SetCellStyle(sheet, fmt.Sprintf("J%d", dataRow), fmt.Sprintf("J%d", dataRow), styles.money); err != nil {
					return err
				}
			} else if err := billingReportSetCell(f, sheet, fmt.Sprintf("J%d", dataRow), billingReportAmount(event.VoucherBalanceAfter, factor), styles.money); err != nil {
				return err
			}
			prevBalance = event.BalanceAfter
			prevVoucherBalance = event.VoucherBalanceAfter
			prevSet = true
		}
		row += len(bill.Events)
		row++
	}
	return nil
}

func billingReportWriteChannelSummary(f *excelize.File, sheet string, report *model.BillingReport, factor float64, styles billingReportStyles) error {
	for col, width := range map[string]float64{"A": 7.5, "B": 10.4, "C": 20, "D": 19.8, "E": 20.5, "F": 12, "G": 20} {
		if err := f.SetColWidth(sheet, col, col, width); err != nil {
			return err
		}
	}
	if err := billingReportMergeTitle(f, sheet, 1, 7, "FoxMaas上游渠道账单汇总表", styles.title); err != nil {
		return err
	}
	headers := []interface{}{"序号", "渠道ID", "渠道名称", "账单起止日期", "消费金额", "明细", "备注"}
	if err := billingReportSetRow(f, sheet, 2, headers, styles.center); err != nil {
		return err
	}
	period := billingReportPeriodLabel(report)
	for index, bill := range report.Channels {
		row := index + 3
		values := []struct {
			col   int
			value interface{}
			style int
		}{
			{1, index + 1, styles.center},
			{2, bill.ChannelId, styles.center},
			{3, bill.ChannelName, styles.center},
			{4, period, styles.center},
			{5, billingReportAmount(bill.TotalConsumption, factor), styles.money},
			{6, "查看明细", styles.center},
		}
		for _, item := range values {
			cell, _ := excelize.CoordinatesToCellName(item.col, row)
			if err := billingReportSetCell(f, sheet, cell, item.value, item.style); err != nil {
				return err
			}
		}
	}
	totalRow := len(report.Channels) + 3
	if err := billingReportSetCell(f, sheet, fmt.Sprintf("A%d", totalRow), "合                          计", styles.center); err != nil {
		return err
	}
	if err := f.MergeCell(sheet, fmt.Sprintf("A%d", totalRow), fmt.Sprintf("D%d", totalRow)); err != nil {
		return err
	}
	if len(report.Channels) > 0 {
		if err := f.SetCellFormula(sheet, fmt.Sprintf("E%d", totalRow), fmt.Sprintf("SUM(E3:E%d)", totalRow-1)); err != nil {
			return err
		}
	} else if err := billingReportSetCell(f, sheet, fmt.Sprintf("E%d", totalRow), 0, styles.money); err != nil {
		return err
	}
	return f.SetCellStyle(sheet, fmt.Sprintf("E%d", totalRow), fmt.Sprintf("E%d", totalRow), styles.money)
}

func billingReportWriteChannelDetail(f *excelize.File, sheet string, report *model.BillingReport, factor float64, styles billingReportStyles) error {
	for col, width := range map[string]float64{"A": 7.5, "B": 14.3, "C": 22, "D": 18, "E": 20} {
		if err := f.SetColWidth(sheet, col, col, width); err != nil {
			return err
		}
	}
	period := billingReportPeriodLabel(report)
	bills := report.Channels
	if len(bills) == 0 {
		bills = []*model.BillingReportChannelBill{{}}
	}
	row := 1
	for _, bill := range bills {
		if err := billingReportMergeTitle(f, sheet, row, 5, "FoxMaas上游渠道账单明细表", styles.title); err != nil {
			return err
		}
		row++
		meta := []struct {
			col   int
			value interface{}
		}{
			{1, "渠道ID"}, {2, bill.ChannelId}, {3, bill.ChannelName}, {4, "账单起止日期"}, {5, period},
		}
		for _, item := range meta {
			cell, _ := excelize.CoordinatesToCellName(item.col, row)
			if err := billingReportSetCell(f, sheet, cell, item.value, styles.center); err != nil {
				return err
			}
		}
		if err := f.SetRowHeight(sheet, row, 28); err != nil {
			return err
		}
		row++
		headers := []interface{}{"序号", "日期", "模型名称", "账户实际消费金额", "备注"}
		if err := billingReportSetRow(f, sheet, row, headers, styles.center); err != nil {
			return err
		}
		row++
		for index, event := range bill.Events {
			dataRow := row + index
			values := []struct {
				col   string
				value interface{}
				style int
			}{
				{"A", index + 1, styles.center},
				{"B", billingReportDateNumber(event.At), styles.center},
				{"C", event.ModelName, styles.center},
				{"D", billingReportAmount(event.Amount, factor), styles.money},
				{"E", event.Remark, styles.center},
			}
			for _, item := range values {
				if err := billingReportSetCell(f, sheet, fmt.Sprintf("%s%d", item.col, dataRow), item.value, item.style); err != nil {
					return err
				}
			}
		}
		row += len(bill.Events)
		row++
	}
	return nil
}

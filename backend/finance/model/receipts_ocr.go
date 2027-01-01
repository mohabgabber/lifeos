package model

import (
	"lifeos/backend/internal/finance"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	receiptMerchant = regexp.MustCompile(`(?i)^(?:merchant(?: name)?|store(?: name)?|vendor|المتجر|التاجر|اسم التاجر|اسم المتجر)\s*[:：]\s*(.+)$`)
	receiptGroup    = regexp.MustCompile(`(?i)^(?:category|expense category|التصنيف|الفئة)\s*[:：]\s*(.+)$`)
	receiptDate     = regexp.MustCompile(`\b(?:\d{4}[-/.]\d{1,2}[-/.]\d{1,2}|\d{1,2}[-/.]\d{1,2}[-/.]\d{4})\b`)
	receiptCurrency = regexp.MustCompile(`(?i)\b(?:EGP|USD|EUR|GBP|AED|SAR|KWD|BHD|QAR|OMR|JPY|CAD|AUD|INR|TRY|CHF|JOD|LE)\b|جنيه(?:ات)?|ج\s*\.\s*م|ر\s*\.\s*س|د\s*\.\s*ك|[£€]`)
	receiptNumber   = regexp.MustCompile(`[+-]?[0-9][0-9,.]*`)
	receiptGroups   = regexp.MustCompile(`^[0-9]{1,3}(,[0-9]{3})+(\.[0-9]{1,4})?$`)
	receiptMeta     = regexp.MustCompile(`(?i)\b(?:receipt|invoice|date|time|phone|tel|cashier|order|vat no|payment|paid|card|change|cash|balance|reference|qty|quantity|customer|table|thank you|items? count)\b|الوقت|التاريخ|فاتورة|رقم|الهاتف|المدفوع|الباقي|شكرا|عدد الاصناف|عدد المنتجات`)
	receiptLabels   = []struct {
		key     string
		pattern *regexp.Regexp
	}{
		{"subtotal", regexp.MustCompile(`(?i)\bsub[ -]?total\b|المجموع الفرعي|الاجمالي الفرعي|قبل الضريبة`)},
		{"discount", regexp.MustCompile(`(?i)\b(?:discount|coupon|savings)\b|الخصم|خصم`)},
		{"tax", regexp.MustCompile(`(?i)\b(?:tax|vat)\b|ضريب|القيمة المضافة`)},
		{"tip", regexp.MustCompile(`(?i)\b(?:tip|gratuity|service charge)\b|اكرامية|بقشيش|خدمة`)},
		{"total", regexp.MustCompile(`(?i)\b(?:grand total|total|amount due|balance due|net amount)\b|الاجمالي|اجمالي|المجموع|المطلوب دفعه|المبلغ المستحق`)},
	}
)

func normalizeReceipt(r rune) rune {
	switch {
	case r >= '٠' && r <= '٩':
		return r - '٠' + '0'
	case r >= '۰' && r <= '۹':
		return r - '۰' + '0'
	case r == '٫':
		return '.'
	case r == '٬':
		return ','
	case r == '−':
		return '-'
	case r == 'ـ' || unicode.Is(unicode.Cf, r):
		return -1
	default:
		return r
	}
}

func receiptCode(label string) string {
	switch {
	case strings.HasPrefix(label, "ج"), strings.EqualFold(label, "LE"):
		return "EGP"
	case strings.HasPrefix(label, "ر"):
		return "SAR"
	case strings.HasPrefix(label, "د"):
		return "KWD"
	case label == "€":
		return "EUR"
	case label == "£":
		return "GBP"
	default:
		return strings.ToUpper(label)
	}
}

// Parse a complete token. Never turn a malformed amount into a plausible
// one by accepting only the first decimal places or ignoring its sign.
func receiptPrice(token, currency, key string) string {
	if key == "discount" {
		token = strings.TrimPrefix(token, "-")
	}
	token = strings.TrimPrefix(token, "+")
	if receiptGroups.MatchString(token) {
		token = strings.ReplaceAll(token, ",", "")
	} else if _, places, ok := strings.Cut(token, ","); ok && len(places) <= 2 {
		token = strings.Replace(token, ",", ".", 1)
	}
	if !validReceiptValue(token, currency, key != "" && key != "total") {
		return ""
	}
	return token
}

// OCR can leave an isolated digit inside a damaged Arabic or Latin word.
// Never suggest that fragment as the price. A separated minus sign also
// belongs to the amount, even if a currency symbol was removed in between.
func isolatedReceiptPrice(line string, pos []int, currency, key string) string {
	before, after := line[:pos[0]], line[pos[1]:]
	left, _ := utf8.DecodeLastRuneInString(before)
	right, _ := utf8.DecodeRuneInString(after)
	if unicode.IsLetter(left) || unicode.IsLetter(right) || left == '.' || left == ',' {
		return ""
	}
	if key != "discount" && strings.HasSuffix(strings.TrimSpace(before), "-") {
		return ""
	}
	return receiptPrice(line[pos[0]:pos[1]], currency, key)
}

func Extract(text string) Receipt {
	if len(text) > 16000 {
		text = text[:16000]
	}
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "")
	draft := Receipt{Text: text}
	normalized := strings.Map(normalizeReceipt, text)
	for _, label := range receiptCurrency.FindAllString(normalized, -1) {
		code := receiptCode(label)
		if draft.Currency != "" && draft.Currency != code {
			draft.Currency = ""
			draft.Warnings = append(draft.Warnings, "More than one currency is shown. Check the payment currency.")
			break
		}
		draft.Currency = code
	}
	fields := map[string]*string{"total": &draft.Total, "subtotal": &draft.Subtotal, "discount": &draft.Discount, "tax": &draft.Tax, "tip": &draft.Tip}
	pending := ""
	for _, line := range strings.Split(normalized, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			continue
		}
		if label := receiptMerchant.FindStringSubmatch(line); len(label) == 2 && finance.ValidLabel(label[1], 100) {
			draft.Merchant = label[1]
			pending = ""
			continue
		}
		if category := receiptGroup.FindStringSubmatch(line); len(category) == 2 && finance.ValidLabel(category[1], 100) {
			draft.Category = category[1]
			pending = ""
			continue
		}
		if matched := receiptDate.FindString(line); matched != "" {
			if draft.Date == "" {
				for _, format := range []string{"2006-1-2", "2-1-2006", "1-2-2006"} {
					d, err := time.Parse(format, strings.NewReplacer("/", "-", ".", "-").Replace(matched))
					if err == nil && d.Year() >= 1900 {
						draft.Date = d.Format(time.DateOnly)
						if format == "2-1-2006" && d.Day() <= 12 && d.Day() != int(d.Month()) && len(draft.Warnings) < 8 {
							draft.Warnings = append(draft.Warnings, "This date could use day-first or month-first order. Check the purchase date.")
						}
						break
					}
				}
			}
			pending = ""
			continue
		}
		label := strings.NewReplacer("إ", "ا", "أ", "ا", "آ", "ا", "ى", "ي").Replace(line)
		key := ""
		for _, candidate := range receiptLabels {
			if candidate.pattern.MatchString(label) {
				key = candidate.key
				break
			}
		}
		if key == "" && receiptMeta.MatchString(label) {
			pending = ""
			continue
		}
		plain := strings.TrimSpace(receiptCurrency.ReplaceAllString(line, " "))
		positions := receiptNumber.FindAllStringIndex(plain, -1)
		if len(positions) == 0 {
			pending = key
			if key == "" && draft.Merchant == "" && finance.ValidLabel(plain, 100) && strings.IndexFunc(plain, unicode.IsLetter) >= 0 {
				draft.Merchant = plain
			}
			continue
		}
		pos := positions[len(positions)-1]
		name := strings.Trim(plain[:pos[0]]+" "+plain[pos[1]:], " :$-")
		if key == "" && pending != "" && name == "" {
			key = pending
		}
		pending = ""
		if strings.HasPrefix(strings.TrimSpace(plain[pos[1]:]), "%") {
			continue
		}
		price := isolatedReceiptPrice(plain, pos, draft.Currency, key)
		if price == "" {
			if key != "" && len(draft.Warnings) < 8 {
				draft.Warnings = append(draft.Warnings, "Check the unreadable "+key+" on the receipt.")
			}
			continue
		}
		if key != "" {
			value := fields[key]
			if *value != "" && *value != price && len(draft.Warnings) < 8 {
				draft.Warnings = append(draft.Warnings, "Multiple values detected for "+key+". Check the printed receipt.")
			}
			*value = price
			continue
		}
		if draft.Total != "" || len(draft.Items) >= 200 || !finance.ValidLabel(name, 160) || strings.IndexFunc(name, unicode.IsLetter) < 0 {
			continue
		}
		draft.Items = append(draft.Items, ReceiptItem{Name: name, Amount: price})
	}
	if flaggedStatement(normalized) {
		draft.Warnings = append(draft.Warnings, "Possible transfer, reversal or investment settlement. Check the transaction type before creating an expense.")
	}
	draft.Reconcile()
	return draft
}

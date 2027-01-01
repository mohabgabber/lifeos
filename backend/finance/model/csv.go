package model

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"github.com/shopspring/decimal"
	"golang.org/x/text/cases"
	"io"
	"lifeos/backend/internal/finance"
	"lifeos/backend/internal/platform"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxCSVBytes = 512 * 1024
	maxCSVRows  = 1000
)

var csvHeaders = []string{
	"Amounts", "Date", "Description", "Shop", "Category",
	"Kind", "Currency", "Account", "ToAccount", "ToAmount", "ToCurrency",
	"BaseAmount", "BaseCurrency", "Rail", "Note",
	"Subcategory", "Tags", "Direction", "JournalID",
}

// Quoting a CSV field alone does not prevent spreadsheet formula evaluation.
// Escape leading apostrophes too, so an export followed by import is reversible.
func spreadsheetText(s string) string {
	first := strings.TrimLeftFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\uFEFF' })
	initial, _ := utf8.DecodeRuneInString(first)
	if strings.ContainsRune("=+-@'＝＋－＠", initial) {
		return "'" + s
	}
	return s
}

func csvMoney(s, code string) string {
	amount, err := decimal.NewFromString(s)
	if err != nil {
		return ""
	}
	return amount.StringFixed(finance.Scale(code))
}

func csvKind(entry *finance.Record) string {
	if entry.JournalKind != "" {
		return entry.JournalKind
	}
	return entry.Kind
}

func csvMatches(entry *finance.Record, account, recipient, query string) bool {
	if query == "" {
		return true
	}
	fields := []string{
		entry.Name, entry.Shop, entry.Note, entry.Category, entry.Subcategory,
		strings.Join(entry.Tags, " "), entry.Rail, entry.Currency, csvKind(entry), account, recipient,
	}
	terms := fields[:0]
	for _, field := range fields {
		if field != "" {
			terms = append(terms, field)
		}
	}
	return strings.Contains(strings.ToLower(strings.Join(terms, " ")), query)
}

// The caller passes an already authorized, scope-filtered view. In particular,
// transfer names come from that same view, never from the raw household state.
func WriteCSV(w http.ResponseWriter, r *http.Request, view finance.View) error {
	q := r.URL.Query()
	from, to, category := q.Get("from"), q.Get("to"), strings.TrimSpace(q.Get("category"))
	accountID, kind := q.Get("accountId"), q.Get("kind")
	search := strings.ToLower(strings.TrimSpace(q.Get("q")))
	switch kind {
	case "", "income", "expense", "transfer", "fee", "refund", "adjustment":
	default:
		return platform.Bad("Choose a valid transaction type")
	}
	for _, day := range []string{from, to} {
		if day != "" {
			if _, err := time.Parse(time.DateOnly, day); err != nil {
				return platform.Bad("Use a valid YYYY-MM-DD date")
			}
		}
	}
	if from != "" && to != "" && to < from {
		return platform.Bad("End date must be on or after start date")
	}

	accounts := make(map[string]*finance.Record)
	entries := make([]*finance.Record, 0)
	for i := range view.Records {
		entry := &view.Records[i]
		switch entry.Kind {
		case "account":
			accounts[entry.ID] = entry
		case "income", "expense", "transfer":
			if entry.Date < from || (to != "" && entry.Date > to) {
				continue
			}
			if category != "" && !strings.EqualFold(category, entry.Category) {
				continue
			}
			if accountID != "" && entry.AccountID != accountID && (entry.Kind != "transfer" || entry.ToID != accountID) {
				continue
			}
			if kind != "" && kind != csvKind(entry) {
				continue
			}
			entries = append(entries, entry)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Date > entries[j].Date })

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="lifeos.csv"`)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	out := csv.NewWriter(w)
	out.UseCRLF = true
	if err := out.Write(csvHeaders); err != nil {
		return err
	}
	for _, entry := range entries {
		account := accounts[entry.AccountID]
		if account == nil {
			continue
		}
		var recipient, received, destCode string
		if entry.Kind == "transfer" {
			dest := accounts[entry.ToID]
			if dest == nil {
				continue
			}
			recipient, destCode = dest.Name, dest.Currency
			received = csvMoney(entry.ToAmount, destCode)
		}
		if !csvMatches(entry, account.Name, recipient, search) {
			continue
		}
		var direction, tags, journalID string
		if entry.JournalKind == "adjustment" {
			direction = "increase"
			if entry.Kind == "expense" {
				direction = "decrease"
			}
		}
		if len(entry.Tags) > 0 {
			encoded, err := json.Marshal(entry.Tags)
			if err != nil {
				return err
			}
			tags = string(encoded)
		}
		if suffix, ok := strings.CutPrefix(entry.ID, "journal_"); ok {
			journalID, _, _ = strings.Cut(suffix, ".")
		}
		row := []string{
			csvMoney(entry.Amount, entry.Currency), entry.Date, entry.Name, entry.Shop, entry.Category,
			csvKind(entry), entry.Currency, account.Name, recipient, received, destCode,
			view.Values[entry.ID], view.BaseCurrency, entry.Rail, entry.Note,
			entry.Subcategory, tags, direction, journalID,
		}
		for col, s := range row {
			row[col] = spreadsheetText(s)
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

type csvPreviewRow struct {
	Merchant  string `json:"merchant,omitempty"`
	Currency  string `json:"currency,omitempty"`
	Suggested bool   `json:"suggested,omitempty"`
	Name      string `json:"name"`
	Date      string `json:"date"`
	Category  string `json:"category"`
	Amount    string `json:"amount"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
}

type CsvPreview struct {
	Rows        []csvPreviewRow `json:"rows"`
	Imported    int             `json:"imported"`
	Headers     []string        `json:"headers"`
	SHA256      string          `json:"sha256"`
	PreviewHash string          `json:"previewHash,omitempty"`
}

type csvIdentity struct{ date, amount, name, shop string }

// The owning account is fixed for the entire file. Category can change later
// without turning a repeated upload into a second expense.
func expenseKey(entry finance.Record) csvIdentity {
	fold := cases.Fold()
	amount := entry.Amount
	if strings.Contains(amount, ".") {
		amount = strings.TrimSuffix(strings.TrimRight(amount, "0"), ".")
	}
	return csvIdentity{entry.Date, amount, fold.String(strings.TrimSpace(entry.Name)), fold.String(strings.TrimSpace(entry.Shop))}
}

func csvHeadersByName(header []string) (map[string]int, error) {
	if len(header) > 128 {
		return nil, platform.Bad("Import up to 128 columns")
	}
	indices := make(map[string]int, len(header))
	for i, h := range header {
		header[i] = strings.TrimSpace(h)
		key := strings.ToLower(header[i])
		if _, exists := indices[key]; exists || key == "" || !finance.ValidLabel(key, 200) {
			return nil, platform.Bad("Use distinct, nonempty CSV headers up to 200 characters")
		}
		indices[key] = i
	}
	return indices, nil
}

func csvColumns(indices map[string]int, mapping string) (map[string]int, error) {
	if mapping != "" {
		var selected map[string]string
		if len(mapping) > 16*1024 || json.Unmarshal([]byte(mapping), &selected) != nil {
			return nil, platform.Bad("Choose valid CSV column names")
		}
		columns := make(map[string]int)
		used := make(map[int]bool)
		// Preserve export metadata. Remapping columns must never turn a
		// transfer or foreign-currency row into a local expense.
		for _, key := range []string{"kind", "currency", "tags"} {
			if i, ok := indices[key]; ok {
				columns[key], used[i] = i, true
			}
		}
		for key, label := range selected {
			switch key {
			case "amount":
				key = "amounts"
			case "date", "description", "shop", "category", "subcategory", "note", "rail":
			default:
				return nil, platform.Bad("Choose a supported import field")
			}
			if label == "" {
				continue
			}
			i, ok := indices[strings.ToLower(strings.TrimSpace(label))]
			if !ok || used[i] {
				return nil, platform.Bad("Choose a different, existing CSV column for each field")
			}
			columns[key], used[i] = i, true
		}
		for _, key := range []string{"amounts", "date", "description"} {
			if _, ok := columns[key]; !ok {
				return nil, platform.Bad("Map amount, date and description before previewing")
			}
		}
		return columns, nil
	}
	for _, key := range []string{"amounts", "date", "description", "shop"} {
		if _, ok := indices[key]; !ok {
			return nil, platform.Bad("Include Amounts, Date, Description and Shop. Category is optional")
		}
	}
	return indices, nil
}

func csvExpense(row []string, columns map[string]int, account finance.Record) (finance.Record, error) {
	_, extended := columns["kind"]
	field := func(key string) string {
		i, exists := columns[key]
		if !exists || i >= len(row) {
			return ""
		}
		s := strings.TrimSpace(row[i])
		if extended && strings.HasPrefix(s, "'") && spreadsheetText(s[1:]) == s {
			s = s[1:]
		}
		return s
	}
	date := strings.ReplaceAll(field("date"), "/", "-")
	if day, err := time.Parse("2006-1-2", date); err == nil {
		date = day.Format(time.DateOnly)
	}
	entry := finance.Record{
		Kind: "expense", AccountID: account.ID, Name: field("description"), Shop: field("shop"),
		Amount: field("amounts"), Date: date, Category: field("category"), Currency: strings.ToUpper(field("currency")),
		Note: field("note"), Rail: field("rail"), Subcategory: field("subcategory"),
	}
	if extended && !strings.EqualFold(field("kind"), "expense") {
		return entry, platform.Bad("Only expense rows can be imported")
	}
	if raw := field("tags"); raw != "" {
		if json.Unmarshal([]byte(raw), &entry.Tags) != nil || entry.Tags == nil {
			return entry, platform.Bad("Use a JSON array of tags")
		}
	}
	return entry, nil
}

// Both preview and confirmation parse the original file. Confirmation runs
// under the caller's write lock and compares against the latest ledger.
func ImportCSV(r *http.Request, records []finance.Record, userID, base string, members map[string]bool) ([]finance.Record, any, error) {
	r.Body = http.MaxBytesReader(nil, r.Body, maxCSVBytes+64*1024)
	if err := r.ParseMultipartForm(maxCSVBytes); err != nil {
		return records, nil, platform.Bad("Upload one CSV file up to 512 KiB")
	}
	form := r.MultipartForm
	defer form.RemoveAll()
	if len(form.File["file"]) != 1 || len(form.Value["accountId"]) != 1 {
		return records, nil, platform.Bad("Select a CSV file and an account")
	}
	for _, field := range []string{"confirm", "inspect", "mapping", "sha256", "previewHash", "debitSign", "selected"} {
		if len(form.Value[field]) > 1 {
			return records, nil, platform.Bad("Supply each import field once")
		}
	}
	confirm := r.PostForm.Get("confirm")
	inspect := r.PostForm.Get("inspect")
	if (confirm != "" && confirm != "0" && confirm != "1") ||
		(inspect != "" && inspect != "0" && inspect != "1") || (inspect == "1" && confirm == "1") {
		return records, nil, platform.Bad("Invalid import confirmation")
	}
	mapping := r.PostForm.Get("mapping")
	checksum, prior := r.PostForm.Get("sha256"), r.PostForm.Get("previewHash")
	if confirm == "1" && (mapping != "" || prior != "") && (prior == "" || checksum == "") {
		return records, nil, platform.Bad("Preview the selected columns before confirming")
	}
	sign := form.Value["debitSign"]
	negative := len(sign) == 1 && sign[0] == "negative"
	if len(sign) > 0 && !negative && sign[0] != "positive" {
		return records, nil, platform.Bad("Choose the statement debit convention")
	}
	var chosen map[string]string
	if raw := r.PostForm.Get("selected"); raw != "" {
		if confirm != "1" || prior == "" || checksum == "" || len(raw) > 48*1024 || json.Unmarshal([]byte(raw), &chosen) != nil || len(chosen) == 0 || len(chosen) > maxCSVRows {
			return records, nil, platform.Bad("Choose reviewed expense rows and valid categories")
		}
	}
	if negative && mapping == "" {
		return records, nil, platform.Bad("Map columns before choosing signed debit amounts")
	}
	accountID := form.Value["accountId"][0]
	var account finance.Record
	seen := make(map[csvIdentity]bool)
	matchedReceipts := map[[2]string]bool{}
	type splitKey struct{ journal, date string }
	receiptTotals := map[splitKey]decimal.Decimal{}
	markReceipt := func(date, amount string) {
		matchedReceipts[[2]string{date, amount}] = true
		if when, e := time.Parse(time.DateOnly, date); e == nil {
			for _, days := range []int{-2, -1, 1, 2} {
				matchedReceipts[[2]string{when.AddDate(0, 0, days).Format(time.DateOnly), amount}] = true
			}
		}
	}
	latest := map[string]finance.Record{}
	likely := map[[3]string]bool{}
	for i := range records {
		entry := &records[i]
		if entry.Owner != userID {
			continue
		}
		if entry.Kind == "account" && entry.ID == accountID {
			account = *entry
		}
		if entry.Kind == "expense" && entry.AccountID == accountID {
			key := expenseKey(*entry)
			seen[key] = true
			if key.shop != "" {
				likely[[3]string{key.date, key.amount, key.shop}] = true
			}
			if entry.DocumentID != "" {
				markReceipt(key.date, key.amount)
				if entry.JournalKind == "expense" && strings.HasPrefix(entry.ID, "journal_") {
					id, _, _ := strings.Cut(entry.ID, ".part")
					k := splitKey{id, key.date}
					if v, err := decimal.NewFromString(key.amount); err == nil {
						receiptTotals[k] = receiptTotals[k].Add(v)
					}
				}
			} else if entry.JournalKind == "adjustment" || entry.JournalKind == "settlement" {
				matchedReceipts[[2]string{key.date, key.amount}] = true
			}
			if entry.Category != "" && (entry.JournalKind == "" || entry.JournalKind == "expense") {
				shop := key.shop
				if shop == "" {
					shop = key.name
				}
				if shop != "" && entry.Date >= latest[shop].Date {
					latest[shop] = *entry
				}
			}
		}
	}
	for key, total := range receiptTotals {
		markReceipt(key.date, total.String())
	}
	if account.ID == "" {
		return records, nil, platform.Bad("Select an account you own")
	}
	if account.Archived {
		return records, nil, platform.Bad("Restore the account before importing expenses")
	}
	file, err := form.File["file"][0].Open()
	if err != nil {
		return records, nil, platform.Bad("Unable to open the CSV file")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxCSVBytes+1))
	if err != nil || len(raw) > maxCSVBytes {
		return records, nil, platform.Bad("Upload a CSV up to 512 KiB")
	}
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return records, nil, platform.Bad("Save the CSV as UTF-8")
	}
	preview := CsvPreview{Rows: []csvPreviewRow{}, SHA256: platform.Digest(string(raw))}
	if checksum != "" && !strings.EqualFold(preview.SHA256, checksum) {
		return records, nil, platform.Problem{Code: 409, Text: "The CSV has changed. Preview it again"}
	}
	parser := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(raw, []byte("\uFEFF"))))
	parser.FieldsPerRecord = -1
	header, err := parser.Read()
	if err != nil {
		return records, nil, platform.Bad("Expected a CSV header")
	}
	indices, err := csvHeadersByName(header)
	if err != nil {
		return records, nil, err
	}
	preview.Headers = header
	if inspect == "1" {
		return records, preview, nil
	}
	columns, err := csvColumns(indices, mapping)
	if err != nil {
		return records, nil, err
	}

	var pending []finance.Record
	// One reusable account-only buffer exercises the same entry validation
	// as manual writes without scanning the full ledger for each CSV row.
	probe := make([]finance.Record, 1, 2)
	probe[0] = account
	for {
		fields, err := parser.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return records, nil, platform.Bad("Malformed CSV. Check separators and quoting")
		}
		if len(preview.Rows) >= maxCSVRows {
			return records, nil, platform.Bad("Import up to 1000 rows at a time")
		}
		entry, rowErr := csvExpense(fields, columns, account)
		suggested := false
		if entry.Category == "" && mapping != "" {
			ident := expenseKey(entry)
			merchant := ident.shop
			if merchant == "" {
				merchant = ident.name
			}
			entry.Category = latest[merchant].Category
			suggested = entry.Category != ""
		}
		unit := entry.Currency
		if unit == "" {
			unit = account.Currency
		}
		row := csvPreviewRow{Merchant: entry.Shop, Currency: unit, Suggested: suggested, Name: entry.Name, Date: entry.Date, Amount: entry.Amount, Category: entry.Category, Status: "invalid"}
		credit := negative && !strings.HasPrefix(entry.Amount, "-")
		if negative && !credit {
			entry.Amount = strings.TrimPrefix(entry.Amount, "-")
		}
		switch {
		case len(fields) != len(header):
			row.Error = "The column count differs from the header"
		case rowErr != nil:
			row.Error = rowErr.Error()
		case credit:
			row.Status, row.Error = "review", "Credit or unsigned amount. Check refunds, reversals and transfers separately."
		default:
			checked, validation := finance.Mutate(probe, userID, base, http.MethodPost, account.ID+"-preview", entry, members)
			if validation != nil {
				row.Error = validation.Error()
			} else {
				valid := checked[1]
				row.Category = valid.Category
				row.Amount = csvMoney(valid.Amount, account.Currency)
				key := expenseKey(valid)
				if seen[key] {
					row.Status = "duplicate"
					row.Error = "Already in this account or earlier in the file"
				} else if matchedReceipts[[2]string{key.date, key.amount}] {
					row.Status, row.Error = "review", "Matches a receipt or settlement near this date. Review the existing transaction."
				} else if mapping != "" && key.shop != "" && likely[[3]string{key.date, key.amount, key.shop}] {
					row.Status, row.Error = "review", "Another expense has the same date, merchant and amount."
				} else if flaggedStatement(entry.Name + " " + entry.Shop + " " + entry.Note) {
					row.Status, row.Error = "review", "Possible transfer, investment settlement or reversal. Record separately after checking."
				} else {
					seen[key] = true
					row.Status = "valid"
					if key.shop != "" {
						likely[[3]string{key.date, key.amount, key.shop}] = true
					}
					if confirm == "1" {
						category, included := chosen[strconv.Itoa(len(preview.Rows))]
						if chosen == nil || included {
							if included && category != "" && category != valid.Category {
								entry.Category = strings.TrimSpace(category)
								if entry.Category == "" || !finance.ValidLabel(entry.Category, 100) {
									return records, nil, platform.Bad("Check the edited expense category")
								}
								changed, err := finance.Mutate(probe, userID, base, http.MethodPost, account.ID+"-preview", entry, members)
								if err != nil {
									return records, nil, platform.Bad("Check the edited expense category")
								}
								valid = changed[1]
							}
							valid.ID = platform.RandomID()
							pending = append(pending, valid)
						}
					}
				}
			}
		}
		preview.Rows = append(preview.Rows, row)
	}
	if len(preview.Rows) == 0 {
		return records, nil, platform.Bad("No expense rows found")
	}
	// Bind a reviewed import to the file, field selection, destination and
	// duplicate decisions. Older clients still get validation under the lock.
	review, err := json.Marshal([]any{userID, account.ID, account.Version, preview.SHA256, columns, preview.Rows})
	if err != nil {
		return records, nil, err
	}
	if negative {
		review = append(review, []byte("/negative-debits")...)
	}
	preview.PreviewHash = platform.Digest(string(review))
	if confirm == "1" && prior != "" && !strings.EqualFold(preview.PreviewHash, prior) {
		return records, nil, platform.Problem{Code: 409, Text: "The account, mapping or matching expenses changed. Preview again"}
	}
	if chosen != nil && len(pending) != len(chosen) {
		return records, nil, platform.Problem{Code: 409, Text: "A selected row is no longer eligible. Review the import again"}
	}
	preview.Imported = len(pending)
	return append(records, pending...), preview, nil
}

func flaggedStatement(description string) bool {
	for _, word := range strings.FieldsFunc(strings.ToLower(description), func(r rune) bool { return !unicode.IsLetter(r) }) {
		switch word {
		case "transfer", "reversal", "refund", "reversed", "brokerage", "settlement", "dividend", "securities", "chargeback", "xfer", "reimbursement", "broker", "investment", "investments", "reversedpayment", "remittance", "تحويل", "استرداد", "تسوية", "استثمار":
			return true
		}
	}
	return false
}

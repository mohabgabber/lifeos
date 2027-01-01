package model

import (
	"encoding/json"
	"lifeos/backend/internal/platform"
	"reflect"
	"slices"
	"strings"
	"time"
)

type LimitRange struct {
	Days []int  `json:"days"`
	From int    `json:"from"`
	To   int    `json:"to"`
	Rule string `json:"rule"`
}

type limitCharge struct {
	At     int64
	Amount int64
}

type LimitGroup struct {
	Carried      []limitCharge `json:"carried,omitempty"`
	Once         bool          `json:"once,omitempty"`
	ActiveDay    string        `json:"activeDay,omitempty"`
	NotifyOnly   bool          `json:"notifyOnly,omitempty"`
	Icon         string        `json:"icon,omitempty"`
	Rotation     []string      `json:"rotation,omitempty"`
	Hold         int           `json:"hold,omitempty"`
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Targets      []string      `json:"targets"`
	Color        string        `json:"color"`
	Message      string        `json:"message"`
	Intervention string        `json:"intervention"`
	Zone         string        `json:"zone"`
	ResetMinute  int           `json:"resetMinute"`
	WeekStart    int           `json:"weekStart"`
	Daily        int           `json:"daily"`
	Weekend      int           `json:"weekend"`
	Weekly       int           `json:"weekly,omitempty"` // Legacy input only.
	NeedsDaily   bool          `json:"needsDaily,omitempty"`
	Opens        int           `json:"opens"`
	Session      int           `json:"session"`
	Cooldown     int           `json:"cooldown"`
	Delay        int           `json:"delay"`
	Progressive  bool          `json:"progressive"`
	Focus        bool          `json:"focus"`
	Ranges       []LimitRange  `json:"ranges"`
	Baseline     int64         `json:"baseline,omitempty"`
	BaselineAt   int64         `json:"baselineAt,omitempty"`
}

type LimitInterval struct {
	Challenge string `json:"challenge,omitempty"`
	ID        string `json:"id"`
	Group     string `json:"group"`
	Target    string `json:"target"`
	Start     int64  `json:"start"`
	End       int64  `json:"end"`
	Event     string `json:"event,omitempty"`
	Device    string `json:"device,omitempty"`
}

type limitSetup struct {
	Kind     string   `json:"kind"`
	Enabled  bool     `json:"enabled"`
	Targets  []string `json:"targets,omitempty"`
	Seen     int64    `json:"seen,omitempty"`
	Mapped   int      `json:"mapped,omitempty"`
	Expected int      `json:"expected,omitempty"`
}

type LimitRequest struct {
	Review       *pauseReview    `json:"review,omitempty"`
	Setup        *limitSetup     `json:"setup,omitempty"`
	Insights     bool            `json:"insights,omitempty"`
	CancelChange bool            `json:"cancelChange,omitempty"`
	Revision     int             `json:"revision"`
	Rules        *[]LimitGroup   `json:"rules,omitempty"`
	Group        string          `json:"group"`
	Reserve      bool            `json:"reserve"`
	Intervals    []LimitInterval `json:"intervals"`
}

type LimitLease struct {
	Since   int64
	Group   string
	Device  string
	Balance int64
	Until   int64
}

type LimitBook struct {
	Devices   map[string]limitSetup
	Scheduled []LimitGroup
	Effective int64
	Revision  int
	Groups    []LimitGroup
	Leases    []LimitLease
}

type LimitView struct {
	Base     string          `json:"base"`
	DelayCap int             `json:"delayCap"`
	Resumes  int64           `json:"resumes,omitempty"`
	Insights platform.Fields `json:"insights,omitempty"`
	LimitGroup
	Used       int64            `json:"used"`
	BudgetLeft int64            `json:"budgetLeft"`
	Remaining  int64            `json:"remaining"`
	OpensLeft  int              `json:"opensLeft"`
	Offline    int64            `json:"offline"`
	LeaseUntil int64            `json:"leaseUntil"`
	Reset      int64            `json:"reset"`
	Blocked    string           `json:"blocked"`
	Rule       string           `json:"rule"`
	Breakdown  map[string]int64 `json:"breakdown,omitempty"`
}

// Never turn an old weekly total into a day.
func DailyOnly(groups []LimitGroup) bool {
	changed := false
	for i := range groups {
		g := &groups[i]
		if g.Daily < 1 && g.Weekly > 0 {
			g.NeedsDaily = true
		}
		if g.Daily > 0 && g.NeedsDaily {
			g.NeedsDaily = false
			changed = true
		}
		if g.Weekly != 0 || g.Weekend != 0 || g.WeekStart != 1 || g.ResetMinute != 0 {
			g.Weekly, g.Weekend, g.WeekStart, g.ResetMinute = 0, 0, 1, 0
			changed = true
		}
	}
	return changed
}

func ValidateLimitGroups(groups []LimitGroup) error {
	if len(groups) > 60 {
		return platform.Bad("Choose up to 60 limit groups")
	}
	seen := map[string]bool{}
	domains := map[string]string{}
	for _, g := range groups {
		if !PlanDate(g.ActiveDay) {
			return platform.Bad("Check the one-day limit date")
		}
		if g.Icon != "" && !slices.Contains(strings.Fields("Social Games Video Reading Focus Apps"), g.Icon) {
			return platform.Bad("Choose a supported group icon")
		}
		if len(g.Rotation) > 7 || g.Hold < 0 || g.Hold > 1440 {
			return platform.Bad("Choose a delay of at most one day")
		}
		for i, x := range g.Rotation {
			if !slices.Contains(strings.Fields("Pause Breathe Arithmetic Intention Memory Commitment Academy"), x) || slices.Contains(g.Rotation[:i], x) {
				return platform.Bad("Choose different intervention types")
			}
		}
		if (g.Intervention == "Commitment" || slices.Contains(g.Rotation, "Commitment")) && (strings.ContainsAny(g.Message, "\r\n") || len([]rune(strings.TrimSpace(g.Message))) > 96) {
			return platform.Bad("Use one line of up to 96 characters for the commitment")
		}
		if !DailyKey.MatchString(g.ID) || seen[g.ID] || strings.TrimSpace(g.Name) == "" || len(g.Name) > 120 || len(g.Message) > 300 || len(g.Color) > 12 || len(g.Targets) == 0 || len(g.Targets) > 100 || (g.Daily < 1 && !(g.NeedsDaily && g.Daily == 0)) || g.Daily > 1440 || g.Opens < 0 || g.Opens > 1000 || g.Session < 0 || g.Session > 1440 || g.Delay < 0 || g.Delay > 120 || g.Cooldown < 0 || g.Cooldown > 1440 || len(g.Ranges) > 100 || !slices.Contains(strings.Fields("Pause Breathe Arithmetic Intention Memory Commitment Academy Strict"), g.Intervention) {
			return platform.Bad("Review the group, targets and limits")
		}
		if _, e := time.LoadLocation(g.Zone); e != nil || g.Zone == "" || g.Zone == "Local" {
			return platform.Bad("Choose a shared time zone")
		}
		seen[g.ID] = true
		for _, v := range g.Targets {
			key := strings.ToLower(v)
			if len(v) > 200 || v == "" || seen[key] {
				return platform.Bad("An app or website belongs to another group")
			}
			if host, ok := strings.CutPrefix(v, "site:"); ok && (!DailyBrowserHost.MatchString(host) || strings.Contains(host, "..")) {
				return platform.Bad("Enter a domain without a path")
			}
			if host, ok := strings.CutPrefix(key, "site:"); ok {
				domains[host] = g.ID
			}
			seen[key] = true
		}
		for _, r := range g.Ranges {
			if r.From < 0 || r.To < 0 || r.From >= 1440 || r.To >= 1440 || len(r.Days) == 0 || len(r.Days) > 7 || !slices.Contains([]string{"Allowed", "Restricted", "Blocked"}, r.Rule) {
				return platform.Bad("Choose a valid schedule")
			}
			for _, d := range r.Days {
				if d < 1 || d > 7 {
					return platform.Bad("Choose a weekday")
				}
			}
		}
	}
	for host, group := range domains {
		for _, suffix, ok := strings.Cut(host, "."); ok; _, suffix, ok = strings.Cut(suffix, ".") {
			if other, found := domains[suffix]; found && group != other {
				return platform.Bad("A domain and its subdomains must share one group")
			}
		}
	}
	return nil
}

func (g LimitGroup) Rule(now time.Time) string {
	if g.NeedsDaily {
		return "Allowed"
	}
	if g.Once && g.ActiveDay != now.Format(time.DateOnly) {
		return "Allowed"
	}
	result := "Restricted"
	marked := false
	minutes := now.Hour()*60 + now.Minute()
	for _, r := range g.Ranges {
		day := now
		if r.From > r.To && minutes < r.To {
			day = day.AddDate(0, 0, -1)
		}
		if !slices.Contains(r.Days, (int(day.Weekday())+6)%7+1) {
			continue
		}
		if r.From < r.To && (minutes < r.From || minutes >= r.To) || r.From > r.To && minutes < r.From && minutes >= r.To {
			continue
		}
		if r.Rule == "Blocked" {
			return r.Rule
		}
		if !marked || r.Rule == "Restricted" {
			result = r.Rule
			marked = true
		}
	}
	return result
}

func (g LimitGroup) Window(now time.Time) (time.Time, time.Time) {
	loc, _ := time.LoadLocation(g.Zone)
	return g.windowIn(now, loc)
}

// A skipped midnight or 25-hour day must not move tomorrow's reset.
func limitMidnight(day time.Time, offset int) time.Time {
	loc := day.Location()
	date := time.Date(day.Year(), day.Month(), day.Day()+offset, 12, 0, 0, 0, loc)
	h := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, loc)
	if h.Day() != date.Day() {
		if _, end := h.ZoneBounds(); !end.IsZero() {
			return end.In(loc)
		}
	}
	return h
}

func (g LimitGroup) windowIn(now time.Time, loc *time.Location) (time.Time, time.Time) {
	start := limitMidnight(now.In(loc), 0)
	return start, limitMidnight(start, 1)
}

// Sort once before calling. Clip before merging to account for midnight,
// duplicate uploads and browser activity concurrent with desktop time.
func limitUnion(rows []LimitInterval, group string, from, to int64) int64 {
	cursor := from
	var used int64
	for _, v := range rows {
		if v.Group != group || v.Event != "" {
			continue
		}
		end := min(to, v.End)
		used += max(int64(0), end-max(cursor, v.Start))
		cursor = max(cursor, end)
	}
	return used
}

func (g LimitGroup) View(now time.Time, events []LimitInterval, leases []LimitLease, device string) LimitView {
	day, reset := g.Window(now)
	local := now.In(day.Location())
	allowance := g.Daily
	v := LimitView{LimitGroup: g, Base: g.Intervention, DelayCap: g.Delay, Reset: reset.UnixMilli(), OpensLeft: -1, Rule: g.Rule(local), Breakdown: map[string]int64{}}
	v.Used = limitUnion(events, g.ID, day.UnixMilli(), now.UnixMilli())
	if g.BaselineAt >= day.UnixMilli() {
		v.Used += g.Baseline
	}
	for _, charge := range g.Carried {
		if charge.At >= day.UnixMilli() {
			v.Used += charge.Amount
		}
	}
	v.BudgetLeft = max(int64(0), int64(allowance)*60000-v.Used)
	v.Remaining = v.BudgetLeft
	opens := 0
	var exit int64
	for _, r := range events {
		if r.Group == g.ID && (r.Event == "leave" || r.Event == "exit") {
			exit = max(exit, r.End)
		}
		if r.Group != g.ID || r.End < day.UnixMilli() {
			continue
		}
		switch r.Event {
		case "open":
			opens++
		case "exit", "leave":
			exit = max(exit, r.End)
		case "":
			v.Breakdown[r.Target] += r.End - max(day.UnixMilli(), r.Start)
			v.Breakdown["device:"+r.Device] += r.End - max(day.UnixMilli(), r.Start)
		default:
			v.Breakdown[r.Event]++
		}
	}
	if len(g.Rotation) > 0 && g.Intervention != "Strict" {
		v.Intervention = g.Rotation[opens%len(g.Rotation)]
	}
	if g.Progressive {
		steps := []int{3, 5, 8, 12, 20, 30}
		v.Delay = min(max(3, g.Delay), steps[min(opens, len(steps)-1)])
	}
	if g.Opens > 0 {
		v.OpensLeft = max(0, g.Opens-opens)
	}
	available := v.Remaining
	var leaseExpiry int64
	for _, l := range leases {
		if l.Group != g.ID || l.Until <= now.UnixMilli() {
			continue
		}
		if l.Device == device {
			v.Offline = min(int64(120000), l.Balance)
			v.LeaseUntil = l.Until
		} else {
			v.Remaining -= l.Balance
			if l.Balance > 0 && (leaseExpiry == 0 || l.Until < leaseExpiry) {
				leaseExpiry = l.Until
			}
		}
	}
	v.Remaining = max(0, v.Remaining)
	v.Offline = min(v.Offline, v.Remaining)
	switch {
	case v.Rule == "Blocked":
		v.Blocked = "Scheduled block"
	case v.Rule == "Allowed":
	case v.Remaining == 0 && available > 0:
		v.Blocked = "Held by another device"
	case v.Remaining == 0:
		v.Blocked = "Allowance reached"
	case v.OpensLeft == 0:
		v.Blocked = "Open limit reached"
	case exit+int64(g.Cooldown)*60000 > now.UnixMilli():
		v.Blocked = "Cooling down until " + time.UnixMilli(exit+int64(g.Cooldown)*60000).In(day.Location()).Format("15:04")
	case g.Intervention == "Strict":
		v.Blocked = "Strict restriction"
	}
	if v.Blocked != "" {
		reset := v.Reset
		if v.OpensLeft != 0 && v.Remaining == 0 && available > 0 && leaseExpiry > 0 {
			reset = leaseExpiry
		}
		if v.Remaining > 0 && v.OpensLeft != 0 {
			reset = now.UnixMilli()
		}
		earliest := max(reset, exit+int64(g.Cooldown)*60000)
		// Recheck overlapping and overnight restrictions at every candidate boundary.
		candidates := []int64{earliest}
		for offset := -1; offset <= 8; offset++ {
			date := local.AddDate(0, 0, offset)
			for _, r := range g.Ranges {
				for _, m := range []int{r.From, r.To} {
					t := time.Date(date.Year(), date.Month(), date.Day(), m/60, m%60, 0, 0, date.Location())
					if t.After(local) {
						candidates = append(candidates, t.UnixMilli())
					}
				}
			}
		}
		slices.Sort(candidates)
		for _, candidate := range candidates {
			rule := g.Rule(time.UnixMilli(candidate).In(day.Location()))
			if rule == "Allowed" || rule != "Blocked" && g.Intervention != "Strict" && candidate >= earliest {
				v.Resumes = candidate
				break
			}
		}
	}
	return v
}

// Reserve small rolling slices. Replacing a device's own lease must never
// release another device's allocation. A delayed exit cannot cancel a newer
// session. Only confirmed intervals spend the daily allowance.
func (b *LimitBook) Reserve(v *LimitView, device string, now int64) bool {
	if v.Remaining <= 0 || v.Rule != "Restricted" || v.Blocked != "" && v.Blocked != "Open limit reached" {
		return false
	}
	slot := -1
	for i, l := range b.Leases {
		if l.Device == device && l.Group == v.ID {
			slot = i
			break
		}
	}
	if v.Blocked == "Open limit reached" && (slot < 0 || b.Leases[slot].Until <= now) {
		return false
	}
	if slot < 0 {
		if len(b.Leases) >= 300 {
			return false
		}
		slot = len(b.Leases)
		b.Leases = append(b.Leases, LimitLease{})
	}
	v.Offline = min(int64(120000), v.Remaining)
	v.LeaseUntil = min(v.Reset, now+300000)
	b.Leases[slot] = LimitLease{Since: now, Group: v.ID, Device: device, Balance: v.Offline, Until: v.LeaseUntil}
	return true
}

func (b *LimitBook) Reconcile(v LimitInterval) bool {
	for i, l := range b.Leases {
		if l.Device != v.Device || l.Group != v.Group || v.Start >= l.Until {
			continue
		}
		switch v.Event {
		case "exit", "leave":
			if v.End < l.Since {
				continue
			}
			b.Leases = slices.Delete(b.Leases, i, i+1)
			return true
		case "":
			b.Leases[i].Balance = max(int64(0), l.Balance-max(int64(0), v.End-max(l.Since, v.Start)))
			return true
		}
	}
	return false
}

// Store only coverage counts. Client mappings are checked against selected
// rule targets and discarded. No device names or installed inventory.
func (b *LimitBook) noteSetup(kind, key string, enabled bool, selected []string, now int64) bool {
	if b.Devices == nil {
		b.Devices = map[string]limitSetup{}
	}
	next := limitSetup{Kind: kind, Enabled: enabled, Seen: now}
	approved := map[string]bool{}
	for _, x := range selected {
		approved[x] = true
	}
	for _, g := range b.Groups {
		for _, target := range g.Targets {
			site := strings.HasPrefix(target, "site:")
			pc := strings.HasPrefix(target, "PC · ")
			if kind == "browser" && !site || kind == "windows" && !pc || kind == "android" && (site || pc) {
				continue
			}
			next.Expected++
			if enabled && (kind == "browser" || approved[target]) {
				next.Mapped++
			}
		}
	}
	if prev, ok := b.Devices[key]; ok && prev.Kind == kind && prev.Enabled == enabled && prev.Expected == next.Expected && prev.Mapped == next.Mapped && now-prev.Seen < 300000 {
		return false
	}
	for k, v := range b.Devices {
		if now-v.Seen > 30*86400000 {
			delete(b.Devices, k)
		}
	}
	if len(b.Devices) >= 128 {
		first, stamp := "", now
		for k, v := range b.Devices {
			if v.Seen < stamp {
				first, stamp = k, v.Seen
			}
		}
		if first == "" {
			return false
		}
		delete(b.Devices, first)
	}
	b.Devices[key] = next
	return true
}

func DailyLimits(a platform.AppRequest, in LimitRequest, source string) (any, error) {
	if len(in.Intervals) > 120 || source != "" && (in.Rules != nil || in.Insights || in.CancelChange) {
		return nil, platform.Forbidden
	}
	// The signed-in API and the device ticket API use the same serial order.
	if _, err := a.Tx.ExecContext(a.Ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,943))", a.ID); err != nil {
		return nil, err
	}
	row, e := a.Personal("limit-book", "v1")
	if e != nil {
		return nil, e
	}
	var book LimitBook
	if row.Version != 0 {
		if e = json.Unmarshal(row.Data, &book); e != nil {
			return nil, e
		}
	}
	now := time.Now()
	at := now.UnixMilli()
	device := platform.DeviceID(a.Session)
	if source != "" {
		device = platform.DeviceID(source + "/" + a.Session)
	}
	modified := book.Advance(at)
	modified = DailyOnly(book.Groups) || modified
	modified = DailyOnly(book.Scheduled) || modified
	if in.CancelChange {
		if in.Rules != nil || in.Revision != book.Revision || book.Effective == 0 {
			return nil, platform.Problem{Code: 409, Text: "Reload the current limits before cancelling."}
		}
		book.Scheduled = nil
		book.Effective = 0
		book.Revision++
		modified = true
	}
	if in.Rules != nil {
		if book.Effective > 0 {
			return nil, platform.Problem{Code: 409, Text: "Cancel the scheduled edit before making another change."}
		}
		if in.Revision != book.Revision {
			return nil, platform.Problem{Code: 409, Text: "Limits changed on another device. Reload before editing."}
		}
		DailyOnly(*in.Rules)
		if e = ValidateLimitGroups(*in.Rules); e != nil {
			return nil, e
		}
		for i, g := range *in.Rules {
			g.Carried = nil
			g.BaselineAt = at
			g.Baseline = min(max(int64(0), g.Baseline), int64(86400000))
			for _, old := range book.Groups {
				if g.ID == old.ID {
					g.Baseline = old.Baseline
					g.BaselineAt = old.BaselineAt
					g.Carried = slices.Clone(old.Carried)
				}
			}
			(*in.Rules)[i] = g
		}
		if hold := book.CoolingPeriod(*in.Rules); hold > 0 {
			book.Scheduled = *in.Rules
			book.Effective = at + int64(hold)*60000
		} else {
			book.ReplaceGroups(*in.Rules, at)
		}
		book.Revision++
		modified = true
	}
	if source == "browser" {
		modified = book.noteSetup("browser", device, true, nil, at) || modified
	} else if in.Setup != nil {
		setup := in.Setup
		if !slices.Contains([]string{"android", "windows"}, setup.Kind) || len(setup.Targets) > 500 || source != "" && setup.Kind != source {
			return nil, platform.Forbidden
		}
		key := device
		if setup.Kind == "android" {
			key = platform.DeviceID("android/" + a.Session)
		}
		modified = book.noteSetup(setup.Kind, key, setup.Enabled, setup.Targets, at) || modified
	}
	groups := map[string]LimitGroup{}
	for _, g := range book.Groups {
		groups[g.ID] = g
	}
	if len(groups) == 0 && len(in.Intervals) == 0 {
		if modified {
			if _, e = a.Save(row, book); e != nil {
				return nil, e
			}
		}
		return platform.Fields{"revision": book.Revision, "groups": []LimitView{}}, nil
	}
	previous := len(book.Leases)
	book.Leases = slices.DeleteFunc(book.Leases, func(l LimitLease) bool { return l.Until <= at || groups[l.Group].ID == "" })
	modified = modified || len(book.Leases) != previous
	byDate := map[string][]LimitInterval{}
	for _, v := range in.Intervals {
		if !DailyKey.MatchString(v.ID) || v.End < v.Start || v.End > at+5000 || v.End-v.Start > 120000 || v.Start < at-8*86400000 || !slices.Contains([]string{"", "open", "attempt", "exit", "leave", "decline", "emergency"}, v.Event) {
			return nil, platform.Bad("Check the usage interval")
		}
		if source == "browser" && !strings.HasPrefix(v.Target, "site:") || source == "android" && (strings.HasPrefix(v.Target, "site:") || strings.HasPrefix(v.Target, "PC · ")) {
			return nil, platform.Forbidden
		}
		if !slices.Contains(groups[v.Group].Targets, v.Target) {
			current := slices.IndexFunc(book.Groups, func(g LimitGroup) bool { return slices.Contains(g.Targets, v.Target) })
			if current < 0 {
				continue
			}
			v.Group = book.Groups[current].ID
		}
		if v.Event != "attempt" && v.Event != "open" && v.Event != "decline" && v.Event != "leave" {
			v.Challenge = ""
		}
		if v.Challenge != "" && v.Challenge != groups[v.Group].Intervention && !slices.Contains(groups[v.Group].Rotation, v.Challenge) {
			v.Challenge = ""
		}
		v.Device = device
		day := time.UnixMilli(v.Start).UTC().Format(time.DateOnly)
		byDate[day] = append(byDate[day], v)
	}
	events := []LimitInterval{}
	days := 2 // Include all time zones and midnight overlaps.
	if in.Insights {
		days = 16
	}
	for d := 0; d <= max(9, days); d++ {
		day := now.UTC().AddDate(0, 0, -d).Format(time.DateOnly)
		if d > days && len(byDate[day]) == 0 {
			continue
		}
		x, err := a.PersonalSnapshot("limit-use", day)
		if err != nil {
			return nil, err
		}
		chunks := []LimitInterval{}
		if x.Version > 0 {
			if err = json.Unmarshal(x.Data, &chunks); err != nil {
				return nil, err
			}
		}
		prev := len(chunks)
		for _, v := range byDate[day] {
			if slices.ContainsFunc(chunks, func(old LimitInterval) bool { return old.Device == device && old.ID == v.ID }) {
				continue
			}
			chunks = append(chunks, v)
			if book.Reconcile(v) {
				modified = true
			}
		}
		if len(chunks) != prev {
			if _, err = a.Save(x, chunks); err != nil {
				return nil, err
			}
		}
		for _, v := range chunks {
			if !slices.Contains(groups[v.Group].Targets, v.Target) {
				for _, g := range book.Groups {
					if slices.Contains(g.Targets, v.Target) {
						v.Group = g.ID
						break
					}
				}
			}
			events = append(events, v)
		}
	}
	slices.SortFunc(events, func(a, b LimitInterval) int { return int(a.Start - b.Start) })
	views := []LimitView{}
	for _, g := range book.Groups {
		if source != "" {
			g.Targets = slices.DeleteFunc(slices.Clone(g.Targets), func(v string) bool {
				if source == "browser" {
					return !strings.HasPrefix(v, "site:")
				}
				return strings.HasPrefix(v, "site:") || strings.HasPrefix(v, "PC · ")
			})
			if len(g.Targets) == 0 {
				continue
			}
		}
		v := g.View(now, events, book.Leases, device)
		if in.Insights {
			v.Insights = g.History(now, events)
		}
		if in.Reserve && in.Group == g.ID && book.Reserve(&v, device, at) {
			modified = true
		}
		if source != "" {
			v.Breakdown = nil
		}
		views = append(views, v)
	}
	if modified {
		if _, e = a.Save(row, book); e != nil {
			return nil, e
		}
	}
	result := platform.Fields{"revision": book.Revision, "groups": views, "now": at}
	if source == "" && len(book.Devices) > 0 {
		result["devices"] = book.Devices
	}
	if source == "" && book.Effective > 0 {
		result["effective"] = book.Effective
	}
	return result, nil
}

// A merged group carries legacy usage at its original timestamp. Outstanding
// reservations stay withheld until expiry or reconciliation, including a
// delayed upload from a device that still knows the former group identifier.
func (b *LimitBook) ReplaceGroups(next []LimitGroup, at int64) {
	for _, old := range b.Groups {
		if len(old.Targets) == 0 || slices.ContainsFunc(next, func(g LimitGroup) bool { return g.ID == old.ID }) {
			continue
		}
		dest := slices.IndexFunc(next, func(g LimitGroup) bool { return slices.Contains(g.Targets, old.Targets[0]) })
		if dest < 0 {
			continue
		}
		to := &next[dest]
		charges := append(slices.Clone(old.Carried), limitCharge{old.BaselineAt, old.Baseline})
		for _, v := range charges {
			if v.Amount > 0 && v.At > at-8*86400000 {
				to.Carried = append(to.Carried, v)
			}
		}
		// A device may have both leases. Fold them into one held balance
		// until the first post-merge renewal on that device.
		for i, l := range b.Leases {
			if l.Group != old.ID || l.Until <= at {
				continue
			}
			prior := slices.IndexFunc(b.Leases, func(v LimitLease) bool { return v.Group == to.ID && v.Device == l.Device && v.Until > at })
			if prior < 0 {
				b.Leases[i].Group = to.ID
				continue
			}
			v := &b.Leases[prior]
			v.Balance += l.Balance
			v.Since = min(v.Since, l.Since)
			v.Until = max(v.Until, l.Until)
			b.Leases[i].Until = 0
		}
	}
	for i := range next {
		next[i].Carried = slices.DeleteFunc(next[i].Carried, func(v limitCharge) bool { return v.At <= at-8*86400000 })
	}
	b.Groups = next
}

func (b *LimitBook) Advance(now int64) bool {
	if b.Effective <= 0 || now < b.Effective {
		return false
	}
	b.ReplaceGroups(b.Scheduled, now)
	b.Scheduled = nil
	b.Effective = 0
	b.Revision++
	return true
}

func (b *LimitBook) CoolingPeriod(next []LimitGroup) int {
	hold := 0
	for _, g := range b.Groups {
		if g.Hold <= hold {
			continue
		}
		idx := slices.IndexFunc(next, func(candidate LimitGroup) bool { return candidate.ID == g.ID })
		if idx < 0 {
			hold = g.Hold
			continue
		}
		v := next[idx]
		// Presentation can always change immediately. Schedule changes wait since
		// a zone or range adjustment can make a nominally stronger rule weaker.
		v.Name = g.Name
		v.Color = g.Color
		if v.Daily <= g.Daily {
			v.Daily = g.Daily
		}
		if v.Delay >= g.Delay {
			v.Delay = g.Delay
		}
		if v.Cooldown >= g.Cooldown {
			v.Cooldown = g.Cooldown
		}
		if v.Hold >= g.Hold {
			v.Hold = g.Hold
		}
		if !reflect.DeepEqual(g, v) {
			hold = g.Hold
		}
	}
	return hold
}

func (g LimitGroup) History(now time.Time, events []LimitInterval) platform.Fields {
	day, _ := g.Window(now)
	totals := [14]int64{}
	hours := [24]int64{}
	attempts := map[string]int{}
	grants := map[string]int{}
	exits, declined := map[string]int{}, map[string]int{}
	following := map[string]int64{}
	type grant struct {
		label string
		last  int64
	}
	active := map[string]grant{}
	var longest, run int64
	emergency := 0
	start := limitMidnight(day, -13)
	var cursor int64
	for _, event := range events {
		if event.Group != g.ID || event.End < start.UnixMilli() {
			continue
		}
		label := event.Challenge
		if label == "" {
			label = "Unspecified"
		}
		if event.Event == "attempt" {
			attempts[label]++
		}
		switch event.Event {
		case "open":
			grants[label]++
			active[event.Device] = grant{label, event.Start}
		case "leave":
			if v, ok := active[event.Device]; ok {
				label = v.label
			}
			exits[label]++
			delete(active, event.Device)
		case "exit":
			delete(active, event.Device)
		case "decline":
			declined[label]++
			delete(active, event.Device)
		case "emergency":
			emergency++
			delete(active, event.Device)
		case "":
			if v, ok := active[event.Device]; ok {
				// Only attribute nearby foreground observations to an open. Never
				// infer use through a long gap, expired lease, or missing event.
				if event.Start-v.last > 120000 {
					delete(active, event.Device)
				} else {
					following[v.label] += max(int64(0), event.End-max(v.last, event.Start))
					v.last = max(v.last, event.End)
					active[event.Device] = v
				}
			}
		}
		if event.Event != "" {
			continue
		}
		at := max(start.UnixMilli(), cursor, event.Start)
		stop := min(now.UnixMilli(), event.End)
		if event.Start > cursor {
			run = 0
		}
		run += max(int64(0), stop-at)
		longest = max(longest, run)
		for at < stop {
			local := time.UnixMilli(at).In(day.Location())
			bucket, next := g.windowIn(local, day.Location())
			index := int(time.Date(bucket.Year(), bucket.Month(), bucket.Day(), 0, 0, 0, 0, time.UTC).Sub(time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
			hourEnd := local.Add(time.Hour - time.Duration(local.Minute())*time.Minute - time.Duration(local.Second())*time.Second - time.Duration(local.Nanosecond()))
			to := min(hourEnd.UnixMilli(), stop, next.UnixMilli())
			if to <= at {
				break
			}
			if index >= 0 && index < len(totals) {
				totals[index] += to - at
				hours[local.Hour()] += to - at
			}
			at = to
		}
		cursor = max(cursor, stop)
	}
	observed, within := 0, 0
	for i, amount := range totals {
		if i == len(totals)-1 || amount == 0 {
			continue
		}
		observed++
		limit := g.Daily
		if amount <= int64(limit)*60000 {
			within++
		}
	}
	return platform.Fields{"days": totals, "hours": hours, "attempts": attempts, "grants": grants, "first": start.Format(time.DateOnly), "observed": observed, "within": within, "longest": longest, "exits": exits, "emergency": emergency, "declined": declined, "following": following}
}

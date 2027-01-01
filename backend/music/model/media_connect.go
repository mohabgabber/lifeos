package model

import (
	"lifeos/backend/internal/platform"
	"slices"
	"sync"
	"time"
)

// Device identifiers are pseudonyms. Neither credentials, stream URLs nor
// media bytes are relayed. The destination uses its own library and tickets.
type ConnectState struct {
	Queue     MusicQueue `json:"queue"`
	Duration  float64    `json:"duration"`
	Speed     float64    `json:"speed"`
	Volume    float64    `json:"volume"`
	Playing   bool       `json:"playing"`
	Live      bool       `json:"live"`
	Deadline  int64      `json:"deadline"`
	Episodes  int        `json:"episodes"`
	Caption   string     `json:"caption"`
	Audio     string     `json:"audio"`
	Cancelled bool       `json:"cancelled"`
}

type ConnectInput struct {
	Name       string        `json:"name"`
	Compact    bool          `json:"compact"`
	Verify     bool          `json:"verify"`
	Session    string        `json:"session"`
	Item       string        `json:"item"`
	Occurrence string        `json:"occurrence"`
	Target     string        `json:"target"`
	Action     string        `json:"action"`
	Nonce      string        `json:"nonce"`
	Ack        string        `json:"ack"`
	Failure    bool          `json:"failure"`
	Value      float64       `json:"value"`
	Revision   int64         `json:"revision"`
	State      *ConnectState `json:"state,omitempty"`
}

type connectCommand struct {
	ConnectInput
	Sender  string    `json:"-"`
	Expires time.Time `json:"-"`
}

type ConnectMove struct {
	From, To, Nonce, Stage string       `json:"-"`
	Until                  time.Time    `json:"-"`
	Snapshot               ConnectState `json:"-"`
}

type ConnectedDevice struct {
	Label string    `json:"-"`
	Seen  time.Time `json:"-"`
}

type ConnectHub struct {
	Watchers                         map[chan struct{}]string   `json:"-"`
	Mu                               sync.Mutex                 `json:"-"`
	Devices                          map[string]ConnectedDevice `json:"-"`
	Owner, Session, Item, Occurrence string                     `json:"-"`
	Revision, QueueRevision          int64                      `json:"-"`
	Touched                          time.Time                  `json:"-"`
	State                            ConnectState               `json:"-"`
	Commands                         []connectCommand           `json:"-"`
	Receipts                         map[string]string          `json:"-"`
	Move                             *ConnectMove               `json:"-"`
}

var playerHubs = struct {
	sync.Mutex
	values map[string]*ConnectHub
}{values: map[string]*ConnectHub{}}

func HubFor(key string) *ConnectHub {
	playerHubs.Lock()
	defer playerHubs.Unlock()
	h := playerHubs.values[key]
	if h == nil {
		h = &ConnectHub{Devices: map[string]ConnectedDevice{}, Receipts: map[string]string{}, Watchers: map[chan struct{}]string{}}
		playerHubs.values[key] = h
	}
	return h
}

// The authenticated wire carries only an invalidation. Each peer reads
// through the normal API, which re-authorizes the queue and all media.
func (h *ConnectHub) NotifyExcept(device string) {
	for ch, peer := range h.Watchers {
		if peer == device {
			continue
		}
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func validOccurrences(q MusicQueue) bool {
	if len(q.Entries) == 0 {
		return true
	}
	if len(q.Entries) != len(q.IDs) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range q.Entries {
		if id == "" || len(id) > 64 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

func (s ConnectState) Occurrence() string {
	if len(s.Queue.Entries) > 0 {
		return s.Queue.Entries[s.Queue.Index]
	}
	return s.Queue.IDs[s.Queue.Index]
}

func (s ConnectState) Item() string { return s.Queue.IDs[s.Queue.Index] }

func (s ConnectState) Valid() bool {
	q := s.Queue
	return q.Index >= 0 && q.Index < len(q.IDs) && len(q.IDs) <= 5000 && validOccurrences(q) &&
		q.Position >= 0 && q.Position <= 864000 && s.Duration >= 0 && s.Duration <= 864000 &&
		s.Speed >= .25 && s.Speed <= 4 && s.Volume >= 0 && s.Volume <= 1 &&
		s.Episodes >= 0 && s.Episodes <= 100 && len(s.Caption) <= 128 && len(s.Audio) <= 128 &&
		slices.Contains([]string{"all", "off", "one"}, q.Repeat)
}

func (h *ConnectHub) revokePending() {
	for _, pending := range h.Commands {
		h.Receipts[pending.Nonce] = "expired"
	}
	if h.Move != nil && h.Receipts[h.Move.Nonce] == "pending" {
		h.Receipts[h.Move.Nonce] = "expired"
	}
	h.Move = nil
	h.Commands = nil
}

func (h *ConnectHub) Reset() {
	h.Owner = ""
	h.Session = ""
	h.Item = ""
	h.Occurrence = ""
	h.State = ConnectState{}
	h.revokePending()
}

func (h *ConnectHub) Publish(device string, s ConnectState, now time.Time) {
	q, prev := s.Queue, h.State.Queue
	if h.Owner != device || h.Item != s.Item() || h.Occurrence != s.Occurrence() {
		h.Session = platform.RandomID()
		h.Owner = device
		h.Item = s.Item()
		h.Occurrence = s.Occurrence()
		h.revokePending()
	}
	if !slices.Equal(prev.IDs, q.IDs) || !slices.Equal(prev.Entries, q.Entries) || prev.Index != q.Index || prev.Repeat != q.Repeat || prev.Shuffle != q.Shuffle {
		h.QueueRevision++
	}
	h.Touched = now
	h.State = s
	h.Revision++
}

// Keep the source paused, with its decoder intact, until the destination
// sees actual position advancement. A disconnected destination is ambiguous.
// Only a confirmed stop by the owner can authorize a return to the source.
func (h *ConnectHub) Accept(m *ConnectMove, now time.Time, verify bool) {
	h.Move = nil
	snapshot := m.Snapshot
	if verify {
		snapshot.Playing = false
	}
	h.Publish(m.To, snapshot, now)
	if !verify {
		h.Receipts[m.Nonce] = "applied"
		return
	}
	m.Stage = "verify"
	m.Until = now.Add(18 * time.Second)
	h.Move = m
}

func (h *ConnectHub) Settle(device string, in ConnectInput, now time.Time) error {
	m := h.Move
	if m == nil || m.Stage != "verify" || now.After(m.Until) || m.To != device || m.Nonce != in.Nonce || h.Owner != device || in.Session != h.Session {
		return platform.Problem{Code: 409, Text: "Transfer changed. Reconnect to the active device."}
	}
	if in.Action == "stopped" {
		m.Stage = "recover"
		m.Until = now.Add(8 * time.Second)
		h.State.Playing = false
		h.Touched = now
		return nil
	}
	if in.Action != "confirmed" || in.State == nil || in.State.Item() != h.Item || in.State.Occurrence() != h.Occurrence || !slices.Equal(in.State.Queue.IDs, m.Snapshot.Queue.IDs) || !slices.Equal(in.State.Queue.Entries, m.Snapshot.Queue.Entries) {
		return platform.Problem{Code: 409, Text: "The destination changed playback."}
	}
	h.Move = nil
	h.Receipts[m.Nonce] = "applied"
	h.Publish(device, *in.State, now)
	return nil
}

func (h *ConnectHub) Capabilities(cinema bool) []string {
	commands := []string{"pause", "resume", "volume", "move"}
	if !h.State.Live {
		commands = append(commands, "speed", "seek", "previous", "next")
	}
	if !cinema {
		commands = append(commands, "play", "queue", "stop", "timer")
		if !h.State.Live {
			commands = append(commands, "hold")
		}
	}
	return commands
}

// A compact update may borrow only the already authorized sequence of the
// same output session. Never treat an obsolete prefix as a fresh queue.
func (h *ConnectHub) Expand(in ConnectInput, device string) error {
	if in.Action != "poll" || in.State == nil || device != h.Owner || h.Session == "" || in.Session != h.Session || in.Revision != h.QueueRevision {
		return platform.Problem{Code: 409, Text: "The playback queue changed. Refresh the device list."}
	}
	in.State.Queue.IDs = h.State.Queue.IDs
	in.State.Queue.Entries = h.State.Queue.Entries
	if !in.State.Valid() {
		return platform.Bad("Invalid playback update")
	}
	return nil
}

func (h *ConnectHub) Enqueue(in ConnectInput, device string, now time.Time) error {
	if in.Nonce == "" || len(in.Nonce) > 100 {
		return platform.Bad("Invalid control")
	}
	if _, ok := h.Receipts[in.Nonce]; ok {
		return nil
	}
	if h.Owner == "" || in.Session != h.Session || in.Item != h.Item || in.Occurrence != h.Occurrence || h.Move != nil || now.Sub(h.Touched) > 8*time.Second {
		return platform.Problem{Code: 409, Text: "Player changed or disconnected. Open the player and retry."}
	}
	switch in.Action {
	case "move":
		if len(h.Commands) > 0 {
			return platform.Problem{Code: 409, Text: "Wait for the player to confirm the last control."}
		}
		other, ok := h.Devices[in.Target]
		if !ok || in.Target == h.Owner || now.Sub(other.Seen) > 6*time.Second {
			return platform.Problem{Code: 409, Text: "Open the receiving app and retry."}
		}
		h.Move = &ConnectMove{h.Owner, in.Target, in.Nonce, "prepare", now.Add(22 * time.Second), h.State}
	case "queue", "play":
		if in.State == nil || !in.State.Valid() || in.Revision != h.QueueRevision {
			return platform.Problem{Code: 409, Text: "Queue changed. Try again."}
		}
		fallthrough
	case "hold", "timer", "volume", "speed", "pause", "resume", "previous", "next", "seek", "stop":
		if in.Action == "hold" && in.Value != 0 && in.Value != 1 || in.Action == "volume" && (in.Value < 0 || in.Value > 1) || in.Action == "speed" && (in.Value < 0.25 || in.Value > 4) || in.Action == "seek" && (in.Value < 0 || in.Value > 864000) || in.Action == "timer" && (in.Value < -100 || in.Value > float64(now.Add(48*time.Hour).UnixMilli())) {
			return platform.Bad("Invalid playback control")
		}
		if h.State.Live && slices.Contains([]string{"hold", "speed", "seek", "previous", "next"}, in.Action) {
			return platform.Bad("Live radio does not support this action")
		}
		if len(h.Commands) >= 24 {
			return platform.Problem{Code: 409, Text: "Wait for the player to respond."}
		}
		if n := len(h.Commands); n > 0 && slices.Contains([]string{"hold", "speed", "seek", "volume"}, in.Action) && h.Commands[n-1].Action == in.Action {
			h.Receipts[h.Commands[n-1].Nonce] = "superseded"
			h.Commands = h.Commands[:n-1]
		}
		h.Commands = append(h.Commands, connectCommand{in, device, now.Add(5 * time.Second)})
	default:
		return platform.Bad("Unknown playback control")
	}
	if len(h.Receipts) > 256 {
		for key, status := range h.Receipts {
			if status != "pending" && key != in.Nonce {
				delete(h.Receipts, key)
				if len(h.Receipts) <= 180 {
					break
				}
			}
		}
	}
	h.Receipts[in.Nonce] = "pending"
	return nil
}

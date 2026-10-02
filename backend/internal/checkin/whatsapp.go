package checkin

import (
	"context"
	"errors"
	"strings"
	"sync"
)

// SendMessage is the data forwarded to the WhatsApp record when a registration
// is confirmed (SPEC D8 / AC-R5.4).
type SendMessage struct {
	To        string // configured WhatsApp record (default "whatsapp-record")
	Username  string
	EventName string
	ProofCode string
	Setups    []SetupLine // one line per verified bey
	Photos    [][]byte
}

// SetupLine describes a verified bey combination by part name. A Basic bey
// leaves the CX slots empty; a ratchet-integrated blade leaves Ratchet empty
// (D49). Describe renders the present parts in the order a player reads them.
type SetupLine struct {
	Chip, Blade, OverBlade, AssistBlade, Ratchet, Bit string
}

// Describe joins the parts this bey actually has, in reading order:
// chip, main blade, over blade, assist blade, ratchet, bit.
func (l SetupLine) Describe() string {
	parts := make([]string, 0, 6)
	for _, p := range []string{l.Chip, l.Blade, l.OverBlade, l.AssistBlade, l.Ratchet, l.Bit} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " / ")
}

// Sender is the WhatsApp adapter boundary. Implementations must never be
// required for a confirmation to succeed (AC-R5.4).
type Sender interface {
	Send(ctx context.Context, m SendMessage) error
}

// discardSender is the default in tests: it records nothing and never fails,
// so tests run without WhatsApp credentials.
type discardSender struct{}

func (discardSender) Send(context.Context, SendMessage) error { return nil }

// logSender is the production default: it logs the would-be send and never
// blocks confirmation (D8 mock-in-dev until credentials exist).
type logSender struct {
	log func(format string, args ...any)
}

func (s logSender) Send(_ context.Context, m SendMessage) error {
	s.log("whatsapp: would send %d photo(s) for %s at %s (code %s) to %s",
		len(m.Photos), m.Username, m.EventName, m.ProofCode, m.To)
	return nil
}

// Recorder captures sends in memory for tests (AC-R5.4).
type Recorder struct {
	mu    sync.Mutex
	sends []SendMessage
}

func (r *Recorder) Send(_ context.Context, m SendMessage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sends = append(r.sends, m)
	return nil
}

// Sends returns a copy of the recorded messages.
func (r *Recorder) Sends() []SendMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]SendMessage, len(r.sends))
	copy(out, r.sends)
	return out
}

// failSender errors, to prove confirmations never depend on WhatsApp.
type failSender struct{}

var errSenderDown = errors.New("whatsapp sender is down")

func (failSender) Send(context.Context, SendMessage) error { return errSenderDown }

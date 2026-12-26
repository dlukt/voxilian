package sim

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Chat channels are wire-stable (§9.6). Only the group-specific
// request can select ChatGroup.
const (
	ChatSpeech uint8 = 1
	ChatYell   uint8 = 2
	ChatGroup  uint8 = 4
	ChatEmote  uint8 = 6
)

// ChatViewer is a trusted snapshot of the recipient's identity
// and server-assigned membership. Zero represents no group.
type ChatViewer struct {
	Entity EntityID
	Group  uint64
}

type ChatRequest struct {
	Speaker ChatViewer
	Channel uint8
	Text    string
	Muted   bool
	Viewers []ChatViewer
}

func (r ChatRequest) Valid() bool {
	switch r.Channel {
	case ChatSpeech, ChatYell, ChatGroup, ChatEmote:
	default:
		return false
	}
	return len(r.Text) <= 512 && utf8.ValidString(r.Text) && strings.TrimSpace(r.Text) != "" && strings.IndexFunc(r.Text, unicode.IsControl) < 0
}

func (r ChatRequest) apply(e *Engine) ([]EntityID, error) {
	speaker, err := e.resolveActivePlayer(r.Speaker.Entity)
	if err != nil {
		return nil, err
	}
	if !r.Valid() || r.Muted || r.Channel == ChatGroup && r.Speaker.Group == 0 {
		return nil, ErrActionDenied
	}
	if r.Channel == ChatSpeech && e.answerSpell(speaker, r.Text) {
		return nil, nil
	}
	audience := make([]EntityID, 0, len(r.Viewers))
	for _, recipient := range r.Viewers {
		listener, err := e.registry.lookup(recipient.Entity)
		if err != nil || !listener.isPlayer {
			continue
		}
		if r.Channel == ChatGroup {
			if recipient.Group != r.Speaker.Group {
				continue
			}
		} else {
			radius := 50.0
			if r.Channel == ChatYell || r.Channel == ChatSpeech && e.eavesdropping(listener.id) {
				radius = 96
			}
			a, b := speaker.position, listener.position
			x, y, z := a.X-b.X, a.Y-b.Y, a.Z-b.Z
			if x*x+y*y+z*z > radius*radius || !e.sameDistrict(speaker, listener) {
				continue
			}
		}
		audience = append(audience, listener.id)
	}
	return audience, nil
}

// EnqueueChat evaluates distances from one consistent owner turn. It
// never broadcasts a private answer to an active spell prompt.
func (e *Engine) EnqueueChat(ctx context.Context, r ChatRequest) ([]EntityID, error) {
	r.Viewers = slices.Clone(r.Viewers)
	return submitOwner(ctx, e, r)
}

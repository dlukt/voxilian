package gateway

import (
	"context"

	"github.com/dlukt/voxilian/internal/admin"
	"github.com/dlukt/voxilian/internal/proto"
	"github.com/dlukt/voxilian/internal/session"
)

// The sole connection reader owns this budget. Role and deadline checks
// precede argument decoding, including during the gameplay grace period.
func (s *Server) handleAdmin(ctx context.Context, ca *connAuth, snap session.Snapshot, seq uint32, d *proto.Decoder) error {
	now := s.now()
	if !ca.operators.allow(now) {
		return &ClientError{Code: proto.ErrorCodeRateLimited, Message: "operator rate limited"}
	}
	actor := admin.Actor{SessionID: snap.ID, AccountID: snap.AccountID, Subject: snap.Sub, Authorized: snap.Authenticated && snap.Admin && now.Before(snap.TokenExp)}
	var req proto.AdminCommand
	if actor.Authorized {
		var err error
		req, err = proto.DecodeAdminCommand(d)
		if err != nil {
			return &ClientError{Code: proto.ErrorCodeProtocol, Message: "malformed operator request"}
		}
	}
	status := s.admin.Run(ctx, actor, req.Args)
	reply := proto.AdminResult{RequestSeq: seq, Status: uint8(status)}
	return s.send(ctx, snap.ID, proto.OpcodeAdminResult, proto.MessageVersion1, func(e *proto.Encoder) error {
		reply.Encode(e)
		return e.Err()
	})
}

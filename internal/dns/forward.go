package dns

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/agentic-software-engineers/o3s/internal/dnswire"
)

// errMismatch reports an answer that belongs to another query.
var errMismatch = errors.New("answer for another query")

// forward asks the host's nameservers in order, each within its attempt and all within the budget, and hands back the
// first answer that settles the query, or else the last failing answer, or else a failure of the server's own.
func (s *Server) forward(ctx context.Context, q query, question *dnsmessage.Question, raw []byte) []byte {
	var list []string
	// Read the nameservers afresh for every query, so a network change applies at once
	if s.o.Upstream != nil {
		var err error
		list, err = s.o.Upstream.Nameservers()
		// Log a nameserver list that fails to read
		if err != nil {
			s.o.Log.Warn("nameservers unread", "err", err)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, s.o.Budget)
	defer cancel()
	var last []byte
	// Ask each nameserver in turn while the budget lasts
	for _, addr := range list {
		// Stop once the budget runs out
		if ctx.Err() != nil {
			break
		}
		answer, err := s.exchange(ctx, addr, raw, q.header.ID, *question)
		// Move on from a nameserver that stays silent
		if err != nil {
			// Log the nameserver as it starts to stay silent
			if _, known := s.failing.LoadOrStore(addr, true); !known {
				s.o.Log.Warn("nameserver failed", "nameserver", addr, "name", question.Name.String(), "err", err)
			}
			continue
		}
		// Log a nameserver that answers again after it stayed silent
		if _, known := s.failing.LoadAndDelete(addr); known {
			s.o.Log.Info("nameserver answers again", "nameserver", addr)
		}
		// Keep a failing answer and move on, so a later nameserver may settle the query
		if failing(answer) {
			last = answer
			continue
		}
		return answer
	}
	// Hand back the last failing answer a nameserver gave
	if last != nil {
		return last
	}
	return q.reply(dnsmessage.RCodeServerFailure, question, nil)
}

// exchange asks one nameserver over UDP, as resolvers do, and asks it again over TCP where the answer comes back
// truncated, handing back the answer once it matches the query.
func (s *Server) exchange(ctx context.Context, addr string, raw []byte, id uint16, question dnsmessage.Question) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, s.o.Attempt)
	defer cancel()
	answer, err := s.ask(ctx, "udp", addr, raw)
	// Ask over TCP for the whole of an answer that came back truncated
	if err == nil && truncated(answer) {
		answer, err = s.ask(ctx, "tcp", addr, raw)
	}
	// Hand back a query that fails to go out, or an answer that fails to arrive
	if err != nil {
		return nil, err
	}
	// Take the answer once it proves to be for this very query
	if !matches(answer, id, question) {
		return nil, errMismatch
	}
	return answer, nil
}

// ask sends the query to one nameserver over the network named, a datagram over UDP and a framed message over TCP,
// and hands back the message that comes back.
func (s *Server) ask(ctx context.Context, network, addr string, raw []byte) ([]byte, error) {
	c, err := s.o.Dial(ctx, network, addr)
	// Hand back a nameserver out of reach
	if err != nil {
		return nil, err
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	_ = c.SetDeadline(deadline)
	// Frame the query on a stream
	if network == "tcp" {
		return dnswire.Exchange(c, raw)
	}
	// Hand back a datagram that fails to go out
	if _, err := c.Write(raw); err != nil {
		return nil, err
	}
	buf := make([]byte, maxUDPAnswer)
	n, err := c.Read(buf)
	// Hand back an answer that fails to arrive
	if err != nil {
		return nil, err
	}
	return buf[:n], nil
}

// maxUDPAnswer is the largest datagram a nameserver's answer can fill.
const maxUDPAnswer = 65535

// truncated reports whether an answer carries the truncation bit.
func truncated(answer []byte) bool {
	var p dnsmessage.Parser
	h, err := p.Start(answer)
	return err == nil && h.Truncated
}

// matches reports whether an answer carries the query's ID and its question.
func matches(answer []byte, id uint16, question dnsmessage.Question) bool {
	var p dnsmessage.Parser
	h, err := p.Start(answer)
	// Turn away an answer whose header fails to parse, or that is itself a query
	if err != nil || !h.Response || h.ID != id {
		return false
	}
	got, err := p.Question()
	return err == nil && got.Type == question.Type && got.Class == question.Class &&
		strings.EqualFold(got.Name.String(), question.Name.String())
}

// failing reports whether an answer is a failure another nameserver may mend.
func failing(answer []byte) bool {
	var p dnsmessage.Parser
	h, err := p.Start(answer)
	return err != nil || h.RCode == dnsmessage.RCodeServerFailure || h.RCode == dnsmessage.RCodeNotImplemented ||
		h.RCode == dnsmessage.RCodeRefused
}

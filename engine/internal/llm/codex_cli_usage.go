package llm

import "sync"

// codexThreadUsage turns the usage a Codex turn reports — the thread's
// running total, restored when the thread is resumed — into the call's own
// share. Measured on codex-cli 0.147.0: three turns of about 14k input
// tokens each reported 27,705, 41,696 and 55,895. Recorded as they came, a
// long pipeline would be charged the sum of its growing totals (the
// claude-code-cli total_cost_usd lesson). Shared by every client in the
// process, since one thread is resumed under different tiers.
var codexThreadUsage = newCodexUsageLedger(1024)

type codexUsageLedger struct {
	mu     sync.Mutex
	limit  int
	totals map[string]Usage
	order  []string
}

func newCodexUsageLedger(limit int) *codexUsageLedger {
	return &codexUsageLedger{limit: limit, totals: map[string]Usage{}}
}

// callUsage returns the share of total that belongs to this call and
// remembers total. resumeID is the thread the call resumed ("" for a fresh
// one), threadID the one its stream named.
//
// A resumed call whose earlier total is unknown — the first one after a
// restart — reports nothing: its share cannot be told apart, and an
// uncounted call is a smaller error than counting the whole thread again.
func (l *codexUsageLedger) callUsage(resumeID, threadID string, total Usage) Usage {
	if total == (Usage{}) {
		return Usage{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	prior, known := l.totals[resumeID]
	if !known && threadID != resumeID {
		prior, known = l.totals[threadID]
	}
	for _, id := range []string{resumeID, threadID} {
		l.rememberLocked(id, total)
	}
	switch {
	case resumeID == "":
		return total
	case !known:
		return Usage{}
	case total.InputTokens < prior.InputTokens || total.OutputTokens < prior.OutputTokens:
		// The thread's counter started over; the total is this call's.
		return total
	default:
		return Usage{
			InputTokens:      total.InputTokens - prior.InputTokens,
			OutputTokens:     total.OutputTokens - prior.OutputTokens,
			CachedTokens:     max(total.CachedTokens-prior.CachedTokens, 0),
			CacheReadTokens:  max(total.CacheReadTokens-prior.CacheReadTokens, 0),
			CacheWriteTokens: max(total.CacheWriteTokens-prior.CacheWriteTokens, 0),
		}
	}
}

func (l *codexUsageLedger) rememberLocked(id string, total Usage) {
	if id == "" {
		return
	}
	if _, ok := l.totals[id]; !ok {
		l.order = append(l.order, id)
		for len(l.order) > l.limit {
			delete(l.totals, l.order[0])
			l.order = l.order[1:]
		}
	}
	l.totals[id] = total
}

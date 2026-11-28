package loop

// This file keeps the skeleton's seams referenced while their stories are open, so that the `unused`
// linter stays green during wave 2. Builders never edit it. The coordinator deletes it at M1 close,
// once `make lint` stays green without it (BLUEPRINT §18.8).
var _ = []any{
	(*run).checkBudget,    // E04-S06
	(*run).callModel,      // E04-S07
	(*run).failureFor,     // E04-S07
	(*run).callContext,    // E04-S05
	(*run).contextFailure, // E04-S05
	(*run).toolGrace,      // E04-S05
	(*run).maybeCompact,   // E06-S05
	(*run).compactNow,     // E06-S05
	(*run).forward,        // E04-S02
	(*run).request,        // E04-S02
	(*run).persistSegment, // E06-S03
	(*run).handleSubmit,   // E04-S04
	(*run).afterNoToolUse, // E04-S04
	(*run).runTools,       // E04-S02
	func(r *run, l *sessionLocks, s *sessionState) any { // fields written or read by later stories
		return []any{
			&r.e.locks, r.fallbacksUsed, r.compactions, r.lastInputTokens, r.lastEstimate, r.sess, // E04-S02, E04-S07, E06-S03, E06-S05
			&l.mu, l.held, s.snap, s.nextSeq, s.segment, // E06-S03
		}
	},
}

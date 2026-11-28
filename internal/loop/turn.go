package loop

import "github.com/evida360/tack/core"

// turn performs one model call and handles its result (§12.5.1 step 11). It returns done=true
// when the run completed successfully. Stub until E04-S02: replace the body, keep the signature.
func (r *run) turn() (done bool, f *core.Failure) {
	return false, &core.Failure{Code: core.FailInternal, Message: MsgInternal + ": turn not implemented"}
}

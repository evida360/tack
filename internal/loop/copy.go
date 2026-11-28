package loop

// Failure messages, copied exactly from BLUEPRINT §11 SCR-08.
const (
	MsgAuth            = "the provider rejected the credentials"                    // CP-SCR08-1
	MsgRateLimited     = "the provider is rate limiting requests"                   // CP-SCR08-2
	MsgUnavailable     = "the model is unavailable after retries"                   // CP-SCR08-3
	MsgOutputInvalid   = "the model did not submit output that matches the schema"  // CP-SCR08-4
	MsgMaxTurns        = "the run reached its turn limit"                           // CP-SCR08-5
	MsgAborted         = "the run was cancelled"                                    // CP-SCR08-6
	MsgTimeout         = "the run timed out"                                        // CP-SCR08-7
	MsgBudget          = "the run reached its budget"                               // CP-SCR08-8
	MsgRefused         = "the model declined the request"                           // CP-SCR08-9
	MsgContextOverflow = "the conversation does not fit the model's context window" // CP-SCR08-10
	MsgSessionBusy     = "another run is using this session"                        // CP-SCR08-11
	MsgBlocked         = "a hook blocked the run"                                   // CP-SCR08-12
	MsgInvalidRequest  = "the request is invalid"                                   // CP-SCR08-13
	MsgInternal        = "an internal error stopped the run"                        // CP-SCR08-14
)

// Model-facing texts, copied exactly from BLUEPRINT §11 SCR-10. %s/%d mark the {placeholders} in order.
const (
	TextUnknownTool      = `Error: there is no tool named "%s". Available tools: %s.`                                                                                                    // CP-SCR10-1
	TextInvalidInput     = `Error: the input does not match the tool's schema: %s`                                                                                                       // CP-SCR10-2
	TextPermissionDenied = `Error: permission denied: %s`                                                                                                                                // CP-SCR10-3
	TextToolTimeout      = `Error: the tool did not finish within %d seconds.`                                                                                                           // CP-SCR10-4
	TextToolCrashed      = `Error: the tool failed unexpectedly.`                                                                                                                        // CP-SCR10-5
	TextTruncated        = `[output truncated: %d more characters]`                                                                                                                      // CP-SCR10-6
	TextInterrupted      = `Error: the previous run was interrupted before this tool finished.`                                                                                          // CP-SCR10-7
	TextSubmitAccepted   = `Output accepted.`                                                                                                                                            // CP-SCR10-8
	TextSubmitInvalid    = `Error: the output does not match the schema: %s. Call %s again with the corrected object.`                                                                   // CP-SCR10-9
	TextSubmitReminder   = `You ended your turn without calling %s. Call %s now with the complete output object; do not answer in plain text.`                                           // CP-SCR10-10
	TextSubmitDesc       = `Submit the final output of this task. Call this exactly once, at the end, with an object that matches the schema. The run ends when the output is accepted.` // CP-SCR10-11
	TextPerToolLimit     = `Error: the limit of %d calls to %s in this run has been reached.`                                                                                            // CP-SCR10-12
	TextBlockedByHook    = `Error: blocked by policy: %s`                                                                                                                                // CP-SCR10-13
	TextRunToolLimit     = `Error: the limit of %d tool calls in this run has been reached.`                                                                                             // CP-SCR10-23
	UntrustedOpen        = `<untrusted-content source="%s">` + "\n"                                                                                                                      // CP-SCR10-26
	UntrustedClose       = "\n" + `</untrusted-content>`                                                                                                                                 // CP-SCR10-26
	ReminderOpen         = "<system-reminder>\n"                                                                                                                                         // CP-SCR10-16
	ReminderClose        = "\n</system-reminder>"                                                                                                                                        // CP-SCR10-16
)

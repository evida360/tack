package loop

import (
	"context"
	"time"
)

// SetSleep replaces how e waits between attempts, so tests never sleep.
func SetSleep(e *Engine, f func(context.Context, time.Duration) error) { e.sleep = f }

// SetJitter replaces e's source of retry jitter, a number in [0,1).
func SetJitter(e *Engine, f func() float64) { e.jitter = f }

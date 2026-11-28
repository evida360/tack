package filestore

// Option configures New.
type Option func(*options)

type options struct {
	noSync bool
}

// WithoutSync skips the fsync after each Append. Use it in tests; a crash may then lose the
// most recent entries.
func WithoutSync() Option { return func(o *options) { o.noSync = true } }

package localruntime

import "github.com/D2LE2/norix/control-plane/internal/db"

// EmbeddedRuntimeEnv is documented in db, which also needs it to describe the local node.
const EmbeddedRuntimeEnv = db.EmbeddedRuntimeEnv

// EmbeddedRuntimeEnabled reports whether the control plane should reconcile
// containers itself (requires a mounted Docker/nerdctl runtime).
func EmbeddedRuntimeEnabled() bool { return db.EmbeddedRuntimeEnabled() }

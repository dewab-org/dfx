package mountinfo

import "runtime"

// runtimeGOOS is the platform the binary was built for. Indirected through a
// variable so tests can exercise the other platform's rules.
var runtimeGOOS = runtime.GOOS

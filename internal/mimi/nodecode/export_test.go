package nodecode

import "testing"

// SetTestRuntime lets the sandbox, which imports this package, be tested here.
func SetTestRuntime(start func(*testing.T, string) *RPCEngine) { testRuntime = start }

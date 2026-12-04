package generateeoatransactions

import (
	"testing"
)

// TestAwaitReceiptsRequired covers the condition that decides whether the task waits
// for receipt callbacks before evaluating its result. failOnReject and failOnSuccess
// must force the wait even when awaitReceipt is off; otherwise the verdict reads the
// counters before the receipts arrive and reports success even if every transaction
// reverted.
func TestAwaitReceiptsRequired(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
		want bool
	}{
		{"nothing set", Config{}, false},
		{"awaitReceipt only", Config{AwaitReceipt: true}, true},
		{"failOnReject forces wait", Config{FailOnReject: true}, true},
		{"failOnSuccess forces wait", Config{FailOnSuccess: true}, true},
		{"failOnReject without awaitReceipt still waits", Config{FailOnReject: true, AwaitReceipt: false}, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := awaitReceiptsRequired(&tc.cfg); got != tc.want {
				t.Fatalf("awaitReceiptsRequired(%+v) = %v, want %v", tc.cfg, got, tc.want)
			}
		})
	}
}

package primegraphcore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// resetUnhandled leaves the shared channel empty and without listeners once
// the test ends, whatever the test subscribed.
func resetUnhandled(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		UnhandledErrors.mu.Lock()
		UnhandledErrors.listeners = nil
		UnhandledErrors.mu.Unlock()
		UnhandledErrors.Clear()
	})
}

// capturedStderr runs fn with os.Stderr redirected into a pipe and returns the
// lines written there.
func capturedStderr(t *testing.T, fn func()) []string {
	t.Helper()
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	previous := os.Stderr
	os.Stderr = writer
	var buffer bytes.Buffer
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(&buffer, reader)
		close(done)
	}()
	func() {
		defer func() { os.Stderr = previous }()
		fn()
	}()
	_ = writer.Close()
	<-done
	_ = reader.Close()
	text := strings.TrimRight(buffer.String(), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

func TestUnhandledHoldsNothingUntilSomethingIsReported(t *testing.T) {
	resetUnhandled(t)
	if got := UnhandledErrors.Last(); got != nil {
		t.Fatalf("Last() = %+v, want nil", got)
	}
}

func TestUnhandledRecordsADslErrorWithCodePayloadPlaceStepAndTime(t *testing.T) {
	resetUnhandled(t)
	before := time.Now()
	capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("not-found", map[string]any{"sku": "A-1"}), "Checkout", "fetchCart")
	})
	after := time.Now()

	record := UnhandledErrors.Last()
	if record == nil {
		t.Fatal("Last() = nil after a report")
	}
	if record.Error.Code != "not-found" || string(record.Error.Payload) != `{"sku":"A-1"}` {
		t.Fatalf("Error = %s %s", record.Error.Code, record.Error.Payload)
	}
	if record.Place != "Checkout" || record.Step != "fetchCart" {
		t.Fatalf("Place, Step = %q, %q", record.Place, record.Step)
	}
	if record.Time.Before(before) || record.Time.After(after) {
		t.Fatalf("Time = %s, want within [%s, %s]", record.Time, before, after)
	}
}

func TestUnhandledRecordsAForeignErrorAsTheStandardErrorObject(t *testing.T) {
	resetUnhandled(t)
	capturedStderr(t, func() {
		UnhandledErrors.Report(errors.New("socket closed"), "Cart", "load")
	})

	record := UnhandledErrors.Last()
	var payload map[string]string
	if err := json.Unmarshal(record.Error.Payload, &payload); err != nil {
		t.Fatalf("payload %s: %v", record.Error.Payload, err)
	}
	want := map[string]string{"code": "INTERNAL_ERROR", "message": "Internal server error"}
	if record.Error.Code != "INTERNAL_ERROR" || fmt.Sprint(payload) != fmt.Sprint(want) {
		t.Fatalf("Error = %s %s", record.Error.Code, record.Error.Payload)
	}
}

func TestUnhandledNamesATransportFailureThroughTheInstalledCoercer(t *testing.T) {
	resetUnhandled(t)
	withTransportCoercer(t, func(error) (string, bool) { return "unavailable", true })
	capturedStderr(t, func() {
		UnhandledErrors.Report(errors.New("connection refused"), "Cart", "load")
	})

	if got := UnhandledErrors.Last().Error.Code; got != "unavailable" {
		t.Fatalf("Code = %q, want unavailable", got)
	}
}

func TestUnhandledPrintsOneLineOfTheFixedShape(t *testing.T) {
	resetUnhandled(t)
	lines := capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("not-found", map[string]any{"sku": "A-1"}), "Checkout", "fetchCart")
	})

	want := []string{`[primegraph] unhandled not-found at Checkout (fetchCart): {"sku":"A-1"}`}
	if fmt.Sprint(lines) != fmt.Sprint(want) {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
}

func TestUnhandledPrintsNullForAPayloadJSONCannotRender(t *testing.T) {
	resetUnhandled(t)
	lines := capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("aborted", func() {}), "Cart", "save")
	})

	want := []string{`[primegraph] unhandled aborted at Cart (save): null`}
	if fmt.Sprint(lines) != fmt.Sprint(want) {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
}

func TestUnhandledKeepsOnlyTheLastReport(t *testing.T) {
	resetUnhandled(t)
	capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("aborted", "first"), "A", "one")
		UnhandledErrors.Report(NewDslError("cancelled", "second"), "B", "two")
	})

	record := UnhandledErrors.Last()
	if record.Error.Code != "cancelled" || record.Place != "B" {
		t.Fatalf("Last() = %+v", record)
	}
}

func TestUnhandledDropsTheLastReportOnClear(t *testing.T) {
	resetUnhandled(t)
	capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("aborted", "x"), "A", "one")
	})

	UnhandledErrors.Clear()

	if got := UnhandledErrors.Last(); got != nil {
		t.Fatalf("Last() = %+v after Clear", got)
	}
}

func TestUnhandledNotifiesAListenerSynchronouslyAfterTheReportIsRecorded(t *testing.T) {
	resetUnhandled(t)
	var seen []UnhandledError
	var lastSeen *UnhandledError
	UnhandledErrors.Subscribe(func(record UnhandledError) {
		seen = append(seen, record)
		lastSeen = UnhandledErrors.Last()
	})

	capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("aborted", "x"), "A", "one")
	})

	if len(seen) != 1 || seen[0].Error.Code != "aborted" {
		t.Fatalf("seen = %+v", seen)
	}
	if lastSeen == nil || lastSeen.Step != "one" {
		t.Fatalf("Last() inside the listener = %+v", lastSeen)
	}
}

func TestUnhandledStopsNotifyingAfterUnsubscribe(t *testing.T) {
	resetUnhandled(t)
	calls := 0
	unsubscribe := UnhandledErrors.Subscribe(func(UnhandledError) { calls++ })

	capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("aborted", "x"), "A", "one")
		unsubscribe()
		unsubscribe()
		UnhandledErrors.Report(NewDslError("aborted", "y"), "A", "two")
	})

	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestUnhandledTreatsEachSubscriptionOfTheSameListenerOnItsOwn(t *testing.T) {
	resetUnhandled(t)
	calls := 0
	listener := func(UnhandledError) { calls++ }
	first := UnhandledErrors.Subscribe(listener)
	UnhandledErrors.Subscribe(listener)

	first()
	capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("aborted", "x"), "A", "one")
	})

	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestUnhandledIsolatesAPanickingListener(t *testing.T) {
	resetUnhandled(t)
	var order []string
	UnhandledErrors.Subscribe(func(UnhandledError) { order = append(order, "first") })
	UnhandledErrors.Subscribe(func(UnhandledError) { panic("listener broke") })
	UnhandledErrors.Subscribe(func(UnhandledError) { order = append(order, "third") })

	lines := capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("aborted", "x"), "A", "one")
	})

	if fmt.Sprint(order) != "[first third]" {
		t.Fatalf("order = %v", order)
	}
	want := []string{
		`[primegraph] unhandled aborted at A (one): "x"`,
		`[primegraph] unhandled error listener failed: listener broke`,
	}
	if fmt.Sprint(lines) != fmt.Sprint(want) {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
	if UnhandledErrors.Last().Error.Code != "aborted" {
		t.Fatalf("Last() = %+v", UnhandledErrors.Last())
	}
}

func TestUnhandledLetsAListenerUnsubscribeItselfWhileItIsBeingNotified(t *testing.T) {
	resetUnhandled(t)
	var order []string
	var unsubscribe func()
	unsubscribe = UnhandledErrors.Subscribe(func(UnhandledError) {
		order = append(order, "self")
		unsubscribe()
	})
	UnhandledErrors.Subscribe(func(UnhandledError) { order = append(order, "other") })

	capturedStderr(t, func() {
		UnhandledErrors.Report(NewDslError("aborted", "x"), "A", "one")
		UnhandledErrors.Report(NewDslError("aborted", "y"), "A", "two")
	})

	if fmt.Sprint(order) != "[self other other]" {
		t.Fatalf("order = %v", order)
	}
}

func TestUnhandledCallsListenersOutsideTheLock(t *testing.T) {
	resetUnhandled(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	UnhandledErrors.Subscribe(func(record UnhandledError) {
		if record.Place == "blocking" {
			close(entered)
			<-release
		}
	})

	otherFinished := false
	capturedStderr(t, func() {
		blockedDone := make(chan struct{})
		go func() {
			UnhandledErrors.Report(NewDslError("aborted", "x"), "blocking", "one")
			close(blockedDone)
		}()
		<-entered

		otherDone := make(chan struct{})
		go func() {
			UnhandledErrors.Last()
			UnhandledErrors.Subscribe(func(UnhandledError) {})()
			UnhandledErrors.Report(NewDslError("cancelled", "y"), "free", "two")
			close(otherDone)
		}()
		select {
		case <-otherDone:
			otherFinished = true
		case <-time.After(5 * time.Second):
		}
		close(release)
		<-blockedDone
	})

	if !otherFinished {
		t.Fatal("a report on another goroutine waited for a listener")
	}
}

func TestUnhandledNotifiesEveryListenerOncePerReportUnderConcurrentReports(t *testing.T) {
	resetUnhandled(t)
	var calls atomic.Int64
	UnhandledErrors.Subscribe(func(UnhandledError) { calls.Add(1) })
	const goroutines = 8
	const perGoroutine = 50

	capturedStderr(t, func() {
		var wg sync.WaitGroup
		for index := range goroutines {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for range perGoroutine {
					UnhandledErrors.Report(NewDslError("aborted", index), fmt.Sprintf("P%d", index), "s")
				}
			}()
		}
		wg.Wait()
	})

	if got := calls.Load(); got != goroutines*perGoroutine {
		t.Fatalf("calls = %d, want %d", got, goroutines*perGoroutine)
	}
	if UnhandledErrors.Last() == nil {
		t.Fatal("Last() = nil after concurrent reports")
	}
}

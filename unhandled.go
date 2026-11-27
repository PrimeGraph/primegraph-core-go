package primegraphcore

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

// UnhandledError is what the channel keeps of an error nobody received: the
// {Code, Payload} view with the payload as JSON (the one form every report can
// carry, whatever type the raise wrote; nil when it is not JSON at all), the
// graph element it escaped from, the step that was running, and when.
type UnhandledError struct {
	Error DslErrorView[json.RawMessage]
	Place string
	Step  string
	Time  time.Time
}

// UnhandledErrorListener receives every report, synchronously.
type UnhandledErrorListener func(UnhandledError)

type unhandledSubscription struct {
	token    uint64
	listener UnhandledErrorListener
}

type unhandledErrorChannel struct {
	mu        sync.Mutex
	last      *UnhandledError
	nextToken uint64
	// A fresh token per subscription, so the same listener subscribed twice is
	// two subscriptions and each handle removes only its own.
	listeners []unhandledSubscription
}

// UnhandledErrors is the one point every generated package hands an error
// nobody received. It lives in the core because the core is the one module a
// build links once: a channel declared per package would split a graph's
// unhandled errors across as many channels as it has packages. It only keeps
// the last record, prints it and notifies the listeners; what happens next is
// the graph's business. Nothing is installed at init — the channel receives
// only what PrimeGraph code reports to it.
var UnhandledErrors = &unhandledErrorChannel{}

const unhandledPrefix = "[primegraph]"

func (c *unhandledErrorChannel) Report(err error, place string, step string) {
	record := UnhandledError{
		Error: arrivedErrorView(err),
		Place: place,
		Step:  step,
		Time:  time.Now(),
	}
	c.mu.Lock()
	c.last = &record
	snapshot := make([]UnhandledErrorListener, len(c.listeners))
	for i, subscription := range c.listeners {
		snapshot[i] = subscription.listener
	}
	c.mu.Unlock()
	payload := "null"
	if record.Error.Payload != nil {
		payload = string(record.Error.Payload)
	}
	fmt.Fprintf(
		os.Stderr,
		"%s unhandled %s at %s (%s): %s\n",
		unhandledPrefix, record.Error.Code, place, step, payload,
	)
	for _, listener := range snapshot {
		notifyUnhandled(listener, record)
	}
}

// Last is the last report, nil when there is none.
func (c *unhandledErrorChannel) Last() *UnhandledError {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last == nil {
		return nil
	}
	record := *c.last
	return &record
}

// Subscribe returns the func that removes this one subscription; calling it
// again does nothing.
func (c *unhandledErrorChannel) Subscribe(listener UnhandledErrorListener) func() {
	c.mu.Lock()
	token := c.nextToken
	c.nextToken++
	c.listeners = append(c.listeners, unhandledSubscription{token: token, listener: listener})
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		kept := make([]unhandledSubscription, 0, len(c.listeners))
		for _, subscription := range c.listeners {
			if subscription.token != token {
				kept = append(kept, subscription)
			}
		}
		c.listeners = kept
	}
}

func (c *unhandledErrorChannel) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.last = nil
}

// notifyUnhandled runs outside the lock, so a listener may report, subscribe
// or block without holding up another goroutine. A listener's panic is printed
// rather than reported, so a listener that keeps failing cannot feed the
// channel its own failures.
func notifyUnhandled(listener UnhandledErrorListener, record UnhandledError) {
	defer func() {
		if failure := recover(); failure != nil {
			fmt.Fprintf(os.Stderr, "%s unhandled error listener failed: %v\n", unhandledPrefix, failure)
		}
	}()
	listener(record)
}

// arrivedErrorView is the same JSON the error would contribute to a catch: a
// DSL raise its own payload's wire form, anything else the standard error
// object of the code it maps to.
func arrivedErrorView(err error) DslErrorView[json.RawMessage] {
	return DslErrorView[json.RawMessage]{
		Code:    arrivedErrorCode(err),
		Payload: arrivedErrorPayload(err),
	}
}

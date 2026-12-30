// Package bridge provides the small set of runtime services shared by host
// modules. It deliberately does not depend on the parent jsruntime package.
package bridge

import (
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	logger "github.com/Aone2233/nekomari/utils/log"
	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/eventloop"
)

var ErrExecutionTimeout = errors.New("JavaScript execution timeout")

type TurnRunner func(*goja.Runtime, func() error) error

type ErrorReporter func(*goja.Runtime, string, error)

// Runtime is the host-facing service boundary used by JavaScript modules.
type Runtime struct {
	loop    *eventloop.EventLoop
	timeout time.Duration

	callbackMu sync.RWMutex
	runTurn    TurnRunner
	report     ErrorReporter
	onCrash    func(error)
	crash      atomic.Pointer[error] // see contain

	resourceMu      sync.Mutex
	resourceID      uint64
	resources       map[uint64]func()
	resourcesClosed bool
	closed          chan struct{}
}

func New(loop *eventloop.EventLoop, timeout time.Duration) *Runtime {
	return &Runtime{
		loop:      loop,
		timeout:   timeout,
		resources: make(map[uint64]func()),
		closed:    make(chan struct{}),
	}
}

func (r *Runtime) Loop() *eventloop.EventLoop { return r.loop }

func (r *Runtime) Timeout() time.Duration { return r.timeout }

func (r *Runtime) SetTurnRunner(run TurnRunner) {
	r.callbackMu.Lock()
	r.runTurn = run
	r.callbackMu.Unlock()
}

func (r *Runtime) SetErrorReporter(report ErrorReporter) {
	r.callbackMu.Lock()
	r.report = report
	r.callbackMu.Unlock()
}

// SetCrashHandler sets what is told, on a goroutine of its own, that the runtime is
// finished; see contain.
func (r *Runtime) SetCrashHandler(onCrash func(error)) {
	r.callbackMu.Lock()
	r.onCrash = onCrash
	r.callbackMu.Unlock()
}

// RunOnLoop queues job on the event loop and reports whether the loop still runs. A job
// calls the script through RunJob; whatever goes wrong around that is contained here.
func (r *Runtime) RunOnLoop(job func(*goja.Runtime)) bool {
	return r.loop.RunOnLoop(func(vm *goja.Runtime) {
		if err := r.contain(vm, func() error { job(vm); return nil }); err != nil {
			r.reportError(vm, "event loop", err)
		}
	})
}

func (r *Runtime) reportError(vm *goja.Runtime, name string, err error) {
	r.callbackMu.RLock()
	report := r.report
	r.callbackMu.RUnlock()
	if report != nil {
		report(vm, name, err)
	}
}

func (r *Runtime) RunTurn(vm *goja.Runtime, job func() error) error {
	r.callbackMu.RLock()
	run := r.runTurn
	r.callbackMu.RUnlock()
	if run == nil {
		return job()
	}
	return run(vm, job)
}

// RunJob executes one asynchronous host callback as a bounded JavaScript turn.
func (r *Runtime) RunJob(vm *goja.Runtime, name string, job func() error) error {
	if !r.ResourcesOpen() {
		return nil
	}
	if crash := r.crash.Load(); crash != nil {
		return *crash // reported when it happened
	}
	err := r.RunWithDeadline(vm, time.Now().Add(r.timeout), func() error {
		return r.RunTurn(vm, job)
	})
	if err != nil {
		if code, ok := ExitCodeFromError(err); ok && code == 0 {
			return nil
		}
		r.reportError(vm, name, err)
	}
	return err
}

func (r *Runtime) AddResource(close func()) uint64 {
	r.resourceMu.Lock()
	if r.resourcesClosed {
		r.resourceMu.Unlock()
		if close != nil {
			close()
		}
		return 0
	}
	r.resourceID++
	id := r.resourceID
	r.resources[id] = close
	r.resourceMu.Unlock()
	return id
}

func (r *Runtime) ResourcesOpen() bool {
	r.resourceMu.Lock()
	open := !r.resourcesClosed
	r.resourceMu.Unlock()
	return open
}

// Closed is closed when the runtime starts closing. RunJob skips every job after
// that, so whoever waits for a script to answer must stop waiting.
func (r *Runtime) Closed() <-chan struct{} { return r.closed }

func (r *Runtime) RemoveResource(id uint64) {
	if id == 0 {
		return
	}
	r.resourceMu.Lock()
	delete(r.resources, id)
	r.resourceMu.Unlock()
}

func (r *Runtime) CloseResources() {
	r.resourceMu.Lock()
	if r.resourcesClosed {
		r.resourceMu.Unlock()
		return
	}
	r.resourcesClosed = true
	close(r.closed)
	resources := make([]func(), 0, len(r.resources))
	for id, close := range r.resources {
		resources = append(resources, close)
		delete(r.resources, id)
	}
	r.resourceMu.Unlock()
	for _, close := range resources {
		if close != nil {
			close()
		}
	}
}

// contain runs fn and turns what it panics with into an error. What Go code throws the
// way a script does is an ordinary script error, even outside of any script function.
// Everything else is a defect in the host that leaves the VM in an unknown state, so the
// runtime runs nothing after it. Without this, one plugin would end the whole process,
// and again after every restart.
func (r *Runtime) contain(vm *goja.Runtime, fn func() error) (err error) {
	defer func() {
		switch cause := recover().(type) {
		case nil:
		case *goja.InterruptedError:
			err = cause
		case *goja.StackOverflowError:
			err = cause
		default:
			crash := fmt.Errorf("JavaScript runtime crashed: %v", cause)
			logger.Error("JavaScript", crash.Error(), "stack", string(debug.Stack()))
			if r.crash.CompareAndSwap(nil, &crash) {
				r.callbackMu.RLock()
				onCrash := r.onCrash
				r.callbackMu.RUnlock()
				if onCrash != nil {
					go onCrash(crash)
				}
			}
			err = crash
		}
	}()
	if exception := vm.Try(func() { err = fn() }); exception != nil {
		return exception
	}
	return err
}

// RunWithDeadline runs Go code that calls the script, and interrupts a script that is
// still busy at the deadline.
func (r *Runtime) RunWithDeadline(vm *goja.Runtime, deadline time.Time, fn func() error) error {
	if crash := r.crash.Load(); crash != nil {
		return *crash
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return ErrExecutionTimeout
	}

	var running atomic.Bool
	var timedOut atomic.Bool
	running.Store(true)
	timerDone := make(chan struct{})
	timer := time.AfterFunc(remaining, func() {
		defer close(timerDone)
		if running.CompareAndSwap(true, false) {
			timedOut.Store(true)
			vm.Interrupt(ErrExecutionTimeout)
		}
	})

	err := r.contain(vm, fn)
	if running.CompareAndSwap(true, false) {
		if !timer.Stop() {
			<-timerDone
		}
	} else {
		<-timerDone
		vm.ClearInterrupt()
	}
	if timedOut.Load() {
		return ErrExecutionTimeout
	}
	var overflow *goja.StackOverflowError
	if errors.As(err, &overflow) {
		return fmt.Errorf("RangeError: Maximum call stack size exceeded%w", err) // goja gives only the place
	}
	return err
}

// Property returns a property of a script's object, or nil when it is missing, undefined
// or null. goja returns a nil interface for a missing one, on which any method panics.
func Property(object *goja.Object, name string) goja.Value {
	value := object.Get(name)
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return nil
	}
	return value
}

package plugin

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/Aone2233/nekomari/internal/scheduler"
	"github.com/dop251/goja"
)

// cronJobSeq gives every registered cron job a process-unique id. Job names
// stay unique across plugin reloads because unload cancels every job of the
// plugin before a new load registers replacements.
var cronJobSeq atomic.Uint64

// registerCron registers one cron job for a plugin. The handler is a
// JavaScript function that runs on the plugin's own event loop each time the
// schedule fires. It is called from the plugin's own event loop. The job is
// removed automatically when the plugin is unloaded or fails to load.
func (m *Manager) registerCron(inst *Instance, spec string, fn goja.Callable) error {
	short := inst.info.Short
	if !inst.ready() {
		return fmt.Errorf("plugin %q runtime is not ready", short)
	}

	// No lock is held here: for an expression that is rarely due, the scheduler looks up
	// to a year ahead, second by second, and requests must not wait for that.
	name := fmt.Sprintf("plugin:%s:%d", short, cronJobSeq.Add(1))
	if err := scheduler.AddContextFunc(name, spec, false, func(ctx context.Context) {
		m.runCronJob(short, name, fn)
	}); err != nil {
		return err
	}
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.runtime == nil { // unloaded in the meantime
		scheduler.Remove(name)
		return fmt.Errorf("plugin %q is not loaded", short)
	}
	inst.cronJobs = append(inst.cronJobs, name)
	return nil
}

func (inst *Instance) ready() bool {
	inst.mu.RLock()
	defer inst.mu.RUnlock()
	return inst.runtime != nil && inst.host != nil
}

// runCronJob bridges one scheduled fire into the plugin event loop. It runs
// on a scheduler goroutine and drops the fire when the plugin was unloaded
// (the job is cancelled with the instance, but a fire may already be queued).
// Errors thrown by the handler are reported to the plugin log by RunJob, and
// those of an async handler by watchPromise.
func (m *Manager) runCronJob(short, name string, fn goja.Callable) {
	inst := m.instanceFor(short)
	if inst == nil {
		return
	}
	inst.mu.RLock()
	host := inst.host
	alive := inst.runtime != nil
	inst.mu.RUnlock()
	if !alive || host == nil {
		return
	}
	host.RunOnLoop(func(vm *goja.Runtime) {
		_ = host.RunJob(vm, "plugin cron "+name, func() error {
			result, err := fn(goja.Undefined())
			if err != nil {
				return err
			}
			m.watchPromise(host, vm, short, "cron job", result)
			return nil
		})
	})
}

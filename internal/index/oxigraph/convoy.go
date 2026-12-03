package oxigraph

import (
	"context"
	"sync/atomic"
)

// convoy.go: how a build goes through the registries that moved (MH 03.12., d43c83f7 (a)).
//
// A registry is read into the store under its lock (apply), one reader at a time; the others find it current
// afterwards. Readers that start together (a round of lanes, or every reader after a join, which moves every
// registry for each of them: the new key is attributed nowhere yet) walk the same registries in the same order.
// Waiting for each lock in turn made them a convoy: one read a registry, the rest queued behind it, then found
// it current and queued behind the one that had moved on to the next (PLAN-lanes-on-kton, findings 21 and 22).
//
// So a build first goes through its registries taking only the locks nobody holds, and leaves a held one for
// later. Then it asks the index again what it holds of those left, in one request, and goes through them the
// same way: a registry another reader finished meanwhile is current and costs nothing. Only when a whole pass
// over what is left finds every lock still held does it wait, for the first of them. Readers so spread over the
// registries instead of queueing behind one another, and each registry is still read by exactly one of them at a
// time, under the same lock, with the same checks: what a build marks current is what apply would have marked.

// convoySkips counts the registries a build left for later because another reader held them, for a test.
var convoySkips atomic.Int64

// waitInTurn waits for every registry's lock in turn, as before convoy.go, for a test that measures both.
var waitInTurn bool

// applyAll brings n registries up to date. reg names the i-th, states is what the index held of each when the
// build read it, and apply reads the i-th from state s, waiting for its lock when wait, and reports whether it
// read anything and whether it skipped the registry because its lock was held (never when wait).
func (d *Daemon) applyAll(ctx context.Context, n int, reg func(i int) string, states map[string]regState,
	apply func(i int, s regState, wait bool) (changed, skipped bool, err error)) error {
	if waitInTurn {
		for i := 0; i < n; i++ {
			if _, _, err := apply(i, states[reg(i)], true); err != nil {
				return err
			}
		}
		return nil
	}
	left := make([]int, n)
	for i := range left {
		left[i] = i
	}
	for first := true; len(left) > 0; first = false {
		if !first {
			// What another reader wrote of the registries left: one that is current now is passed by its
			// position, without its lock.
			regs := make([]string, len(left))
			for j, i := range left {
				regs[j] = reg(i)
			}
			now, err := d.states(ctx, regs)
			if err != nil {
				return err
			}
			for r, s := range now {
				states[r] = s
			}
		}
		var held []int
		for _, i := range left {
			_, skipped, err := apply(i, states[reg(i)], false)
			if err != nil {
				return err
			}
			if skipped {
				held = append(held, i)
			}
		}
		convoySkips.Add(int64(len(held)))
		if len(held) > 0 && len(held) == len(left) && !first {
			// Nothing of what was left could be taken: wait for the first, then go through the rest again.
			if _, _, err := apply(held[0], states[reg(held[0])], true); err != nil {
				return err
			}
			held = held[1:]
		}
		left = held
	}
	return nil
}

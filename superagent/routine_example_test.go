package superagent_test

import (
	"context"
	"fmt"

	"github.com/Icatme/pi-go/superagent"
)

func ExampleRoutineGate_Run() {
	gate, err := superagent.NewRoutineGate(superagent.RoutineConfig{
		Source: "cron",
		Thread: "trial-risks",
	})
	if err != nil {
		panic(err)
	}

	// Tick 1: deterministic probe sees no change -> zero LLM tokens spent.
	first, err := gate.Run(context.Background(),
		func(context.Context) (superagent.RoutineWake, error) {
			return superagent.RoutineWake{Wake: false}, nil
		},
		func(context.Context, superagent.Trigger) (bool, error) {
			panic("wake must not run on no_change")
		},
	)
	if err != nil {
		panic(err)
	}

	// Tick 2: probe detects a change -> emits labeled untrusted wake payload.
	second, err := gate.Run(context.Background(),
		func(context.Context) (superagent.RoutineWake, error) {
			return superagent.RoutineWake{
				Wake:    true,
				EventID: "edge-42",
				Label:   "trial_expiring",
				Data:    map[string]int{"expiring": 2},
			}, nil
		},
		func(_ context.Context, tr superagent.Trigger) (bool, error) {
			fmt.Println("woke:", tr.Source, tr.Thread, tr.ID)
			return true, nil
		},
	)
	if err != nil {
		panic(err)
	}

	fmt.Println("tick1:", first.Status)
	fmt.Println("tick2:", second.Status, second.Label)
	// Output:
	// woke: cron trial-risks edge-42
	// tick1: no_change
	// tick2: woken trial_expiring
}

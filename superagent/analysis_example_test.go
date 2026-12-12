package superagent_test

import (
	"context"
	"fmt"

	"github.com/Icatme/pi-go/superagent"
)

func ExampleAnalysisPool_Run() {
	// All plans sharing this pool can run at most six callbacks at once.
	pool, err := superagent.NewAnalysisPool(6)
	if err != nil {
		panic(err)
	}
	observations := []int{9, 12, 4, 0, 7}
	plan := superagent.AnalysisPlan{Items: len(observations), Parallel: 3}
	report, err := pool.Run(context.Background(), plan, func(_ context.Context, i int) (superagent.AnalysisResult, error) {
		// A real worker can run a read-only inference on authorized evidence.
		if observations[i] == 0 {
			return superagent.AnalysisResult{Failed: true}, nil
		}
		return superagent.AnalysisResult{Answer: fmt.Sprintf("%d units", observations[i])}, nil
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(report.Answers[4])
	fmt.Println("Missing indexes:", report.Failed)
	// Output:
	// 7 units
	// Missing indexes: [3]
}

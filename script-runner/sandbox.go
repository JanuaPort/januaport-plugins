package main

// Platzhalter für den Schalter (JanuaPort/januaport#1923, T1): wird mit dem
// nächsten Commit umgesetzt.

type sandboxStart struct {
	guard func() int
	exec  func(path string, argv, env []string) error
}

func runSandbox(args []string, start sandboxStart) int { return -1 }

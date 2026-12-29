// Package transcript has only tests. They run Dan's desk config
// (examples/desk.json) on fakes, step by step on a fake clock, and
// compare what the fakes saw with golden files in testdata/transcript.
// Code that moves must leave these files the same.
//
// Each .script file is one scenario. Each line is one step. After each
// step the test waits until the engine has no work, and then writes the
// lines of the fakes, sorted. A change to the behaviour changes the
// .golden file. Write the golden files again with:
//
//	go test ./internal/transcript -run Transcript -update
//
// rig_test.go is the only file that knows how to build the engine and
// give it events. A change to the engine API changes only that file.
package transcript

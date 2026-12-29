//go:build !linux

package cec

// Kernel gives the driver of the module: none, as only Linux has the
// kernel CEC API. Every source is "none", and every action fails.
func Kernel() Options { return Options{} }

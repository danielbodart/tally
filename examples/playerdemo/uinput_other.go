//go:build !linux

package main

import "errors"

func openComputer() (computer, error) { return nil, errors.New("-mouse works only on Linux") }

//go:build windows && !latchtest

package main

func locate() (place, error) { return userPlace() }

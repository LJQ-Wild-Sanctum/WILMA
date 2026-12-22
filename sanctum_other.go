//go:build !windows

package main

import (
	"errors"
	"sync/atomic"
)

var sanctumQuickRequested atomic.Bool

func registerSanctumProtocol() error {
	return errors.New("Website link registration is available in the Windows build")
}
func unregisterSanctumProtocol() error { return nil }
func sanctumProtocolRegistered() bool  { return false }
func showSanctumQuick()                { sanctumQuickRequested.Store(true) }
func showSanctumFull(string)           {}

func launchManagedWILMA(string, []string) (bool, error) { return false, nil }
func repairSanctumRegistration(bool) error              { return nil }
func sanctumRegisteredCommand() string                  { return "" }

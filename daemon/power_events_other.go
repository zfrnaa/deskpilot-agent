//go:build !windows

package main

import "context"

func startPowerEventListener(ctx context.Context, onPowerChange func()) {}

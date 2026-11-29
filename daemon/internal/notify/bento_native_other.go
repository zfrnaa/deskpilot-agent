//go:build !windows

package notify

func showNativeBento(title, body, actionCommand string) error { return nil }

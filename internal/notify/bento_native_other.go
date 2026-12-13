//go:build !windows

package notify

func showNativeBento(title, body, actionCommand string) error         { return nil }
func showNativeBentoBlocking(title, body, actionCommand string) error { return nil }

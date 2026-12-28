//go:build windows

package protocol

func LaunchInTerminal(_ string, _ ...string) (bool, error) {
	return false, nil
}

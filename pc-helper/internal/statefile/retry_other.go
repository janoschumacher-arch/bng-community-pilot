//go:build !windows

package statefile

func retry(_ string, check, operation func() error) error {
	if check != nil {
		if err := check(); err != nil {
			return err
		}
	}
	return operation()
}

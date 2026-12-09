package config

import "strconv"

const NoWriteResponseName = "NO_WRITE_RESPONSE"

func NewClientManager(noWriteResponse *bool) Manager {
	manager := NewManager(StageWhileRunning)
	manager.settings[NoWriteResponseName] = Setting{
		Name:          NoWriteResponseName,
		Documentation: "Submit writes without waiting for each response in this CLI session",
		Stage:         StageWhileRunning,
		Get: func() (string, error) {
			return strconv.FormatBool(*noWriteResponse), nil
		},
		set: func(value string) error {
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				return err
			}
			*noWriteResponse = parsed
			return nil
		},
	}
	return manager
}

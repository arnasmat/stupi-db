package internal

import (
	"fmt"
)

const debugOn = true

// todo: use it later with differnt writers to log into files too
func Log(message string) {
	if debugOn {
		writeMessage(message)
	}
}

func writeMessage(message string) {
	fmt.Print(message)
}

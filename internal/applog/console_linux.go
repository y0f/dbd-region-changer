package applog

import (
	"io"
	"os"
)

func openConsole() io.Writer { return os.Stderr }

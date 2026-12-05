package server

import (
	"context"
	"strconv"
)

type context_ = context.Context

func itoa(i int64) string { return strconv.FormatInt(i, 10) }

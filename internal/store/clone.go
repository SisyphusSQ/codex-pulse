package store

func clonePtr[T any](value *T) *T {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func pointerToValue[T any](value T) *T {
	return &value
}

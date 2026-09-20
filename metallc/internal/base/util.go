package base

// Cast type-asserts val to T and panics when it is something else, which is the
// point: a wrong type here is a broken contract, not a case to handle.
func Cast[T any](val any) T {
	return val.(T) //nolint:forcetypeassert // This is the point.
}

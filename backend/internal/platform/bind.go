package platform

// BindEndpoint adapts a feature function to a route without sharing global state.
func BindEndpoint[S, A, B, R any](s S, f func(S, A, B) (R, error)) func(A, B) (R, error) {
	return func(a A, b B) (R, error) { return f(s, a, b) }
}

func BindApp[S, A, B, C, R any](s S, f func(S, A, B, C) (R, error)) func(A, B, C) (R, error) {
	return func(a A, b B, c C) (R, error) { return f(s, a, b, c) }
}

func BindHandler[S, A, B any](s S, f func(S, A, B)) func(A, B) {
	return func(a A, b B) { f(s, a, b) }
}

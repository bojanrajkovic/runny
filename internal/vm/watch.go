package vm

// awaitTerminal returns once current reports a terminal state. Values on
// notify only wake the loop. A subscription can drop a notification when its
// channel is full, and it never replays a notification sent before it
// subscribed, so awaitTerminal calls current again before every wait.
func awaitTerminal[S any](notify <-chan S, current func() S, terminal func(S) bool) {
	for !terminal(current()) {
		<-notify
	}
}

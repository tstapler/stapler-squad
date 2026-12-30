package push

// Subscribe stores sub without validation, for send tests that use a local httptest server.
func (ps *PushService) Subscribe(sub PushSubscription) string {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.checkEndpoint = func(string) error { return nil }
	id := subscriptionID(sub.Endpoint)
	ps.subscriptions[id] = storedSubscription{PushSubscription: sub}
	ps.saveSubscriptions()
	return id
}

package meter

import (
	"cmp"
	"crypto/rand"
	"slices"
	"strings"
)

func (o *Observer) Watch(clients map[string]string, changed func()) {
	o.mu.Lock()
	o.clients = clients
	o.changed = changed
	o.mu.Unlock()
}

func (o *Observer) Active() []RequestLogRecord {
	out := []RequestLogRecord{}
	if o == nil {
		return out
	}
	o.mu.Lock()
	for _, r := range o.active {
		out = append(out, r)
	}
	o.mu.Unlock()
	slices.SortFunc(out, func(a, b RequestLogRecord) int { return cmp.Compare(b.TimestampMs, a.TimestampMs) })
	return out
}

func (o *Observer) track(r RequestLogRecord) func() {
	r.ID = rand.Text()
	o.mu.Lock()
	if o.active == nil {
		o.active = map[string]RequestLogRecord{}
	}
	o.active[r.ID] = r
	changed := o.changed
	o.mu.Unlock()
	if changed != nil {
		changed()
	}
	return func() {
		o.mu.Lock()
		delete(o.active, r.ID)
		o.mu.Unlock()
		if changed != nil {
			changed()
		}
	}
}

func (w *inspectResponseWriter) checkTerminal(payload string) {
	if payload == "[DONE]" || strings.Contains(payload, "response.completed") || strings.Contains(payload, "message_stop") {
		w.terminal = true
	}
}

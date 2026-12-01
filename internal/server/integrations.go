package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/XAER/orbitale/internal/auth"
	"github.com/XAER/orbitale/internal/integrations"
	"github.com/XAER/orbitale/internal/secrets"
	"github.com/XAER/orbitale/internal/store"
)

const (
	minInterval = 5 * time.Second
	maxInterval = time.Hour
	testTimeout = 20 * time.Second
)

// perInstance holds the latest list each integration instance reported.
type perInstance[T any] struct {
	mu   sync.RWMutex
	byID map[string][]T
	less func(a, b T) bool
}

func newPerInstance[T any](less func(a, b T) bool) *perInstance[T] {
	return &perInstance[T]{byID: map[string][]T{}, less: less}
}

func (p *perInstance[T]) set(instance string, items []T) {
	p.mu.Lock()
	p.byID[instance] = items
	p.mu.Unlock()
}

// drop forgets an instance and reports whether it had reported anything.
func (p *perInstance[T]) drop(instance string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.byID[instance]
	delete(p.byID, instance)
	return ok
}

func (p *perInstance[T]) all() []T {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := []T{}
	for _, items := range p.byID {
		out = append(out, items...)
	}
	sort.SliceStable(out, func(i, j int) bool { return p.less(out[i], out[j]) })
	return out
}

// liveState is everything integrations report besides hosts.
type liveState struct {
	guests     *perInstance[integrations.Guest]
	monitors   *perInstance[integrations.Monitor]
	containers *perInstance[integrations.Container]
	dns        *perInstance[integrations.DNSStats]
	storage    *perInstance[integrations.Storage]
	media      *perInstance[integrations.Media]
	values     *perInstance[integrations.ValueSet]
	proxies    *perInstance[integrations.Proxy]
	tailnets   *perInstance[integrations.Tailnet]
	photos     *perInstance[integrations.PhotoLibrary]

	mu    sync.RWMutex
	names map[string]string // instance id -> display name
}

func newLiveState() *liveState {
	return &liveState{
		guests: newPerInstance(func(a, b integrations.Guest) bool {
			if a.Node != b.Node {
				return a.Node < b.Node
			}
			return a.Name < b.Name
		}),
		monitors: newPerInstance(func(a, b integrations.Monitor) bool {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}),
		containers: newPerInstance(func(a, b integrations.Container) bool {
			if a.Environment != b.Environment {
				return a.Environment < b.Environment
			}
			if a.Stack != b.Stack {
				return a.Stack < b.Stack
			}
			return a.Name < b.Name
		}),
		dns:     newPerInstance(func(a, b integrations.DNSStats) bool { return a.Name < b.Name }),
		storage: newPerInstance(func(a, b integrations.Storage) bool { return a.Host < b.Host }),
		media: newPerInstance(func(a, b integrations.Media) bool {
			if a.Kind != b.Kind {
				return a.Kind > b.Kind // servers, then downloads, then *arr apps
			}
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}),
		values: newPerInstance(func(a, b integrations.ValueSet) bool {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}),
		proxies: newPerInstance(func(a, b integrations.Proxy) bool {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}),
		tailnets: newPerInstance(func(a, b integrations.Tailnet) bool {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}),
		photos: newPerInstance(func(a, b integrations.PhotoLibrary) bool {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}),
		names: map[string]string{},
	}
}

func (l *liveState) setName(instance, name string) {
	l.mu.Lock()
	l.names[instance] = name
	l.mu.Unlock()
}

func (l *liveState) name(instance string) string {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.names[instance]
}

// snapshot is what a client needs to draw every page.
func (s *Server) snapshot() map[string]any {
	return map[string]any{
		"hosts":      s.live.Snapshot(),
		"guests":     s.state.guests.all(),
		"monitors":   s.state.monitors.all(),
		"containers": s.state.containers.all(),
		"dns":        s.state.dns.all(),
		"storage":    s.state.storage.all(),
		"media":      s.state.media.all(),
		"values":     s.state.values.all(),
		"proxies":    s.state.proxies.all(),
		"tailnets":   s.state.tailnets.all(),
		"photos":     s.state.photos.all(),
		"serverTime": s.now().Unix(),
	}
}

func (s *Server) publishList(name string, items any) {
	if data, err := json.Marshal(map[string]any{name: items}); err == nil {
		s.hub.Publish(Event{Name: name, Data: data})
	}
}

// EnableAdmin turns on login, encrypted secrets and integrations, and starts
// every enabled integration stored in the database.
func (s *Server) EnableAdmin(ctx context.Context, a *auth.Auth, box *secrets.Box) error {
	s.auth = a
	s.box = box
	s.mgr = integrations.NewManager(s, s.log)
	s.mgr.OnStatus = func(id string, st integrations.Status) {
		if data, err := json.Marshal(map[string]any{"id": id, "status": st}); err == nil {
			s.hub.Publish(Event{Name: "integration", Data: data})
		}
	}
	s.runCtx = ctx
	s.loadTrustedCAs(ctx)
	list, err := s.store.Integrations(ctx)
	if err != nil {
		return err
	}
	for _, in := range list {
		s.startIntegration(in)
	}
	go func() {
		<-ctx.Done()
		s.mgr.StopAll()
	}()
	return nil
}

// ApplyResult implements integrations.Sink.
func (s *Server) ApplyResult(instance, typ string, res integrations.Result, at time.Time) {
	ctx := s.runCtx
	ts := at.Unix()
	fresh := map[string]bool{}
	for _, h := range s.live.Snapshot() {
		if h.Info.Source == "" && h.Online {
			fresh[h.Name] = true
		}
	}
	for _, hb := range res.Hosts {
		// An agent on the same machine is more detailed: keep its data.
		if fresh[hb.Name] {
			continue
		}
		b := hb.Batch
		b.Timestamp = ts
		if err := s.store.Insert(ctx, hb.Name, b.Host, ts, b.Samples); err != nil {
			s.log.Error("integration insert failed", "id", instance, "host", hb.Name, "err", err)
			continue
		}
		snap := s.live.Apply(hb.Name, b, res.Interval)
		if data, err := json.Marshal(snap); err == nil {
			s.hub.Publish(Event{Name: "host", Data: data})
		}
	}
	for _, hs := range res.Samples {
		if err := s.store.InsertSamples(ctx, hs.Host, ts, hs.Samples); err != nil {
			s.log.Error("integration samples insert failed", "id", instance, "err", err)
		}
	}
	if res.Guests != nil {
		s.state.guests.set(instance, res.Guests)
		s.publishList("guests", s.state.guests.all())
	}
	if res.Monitors != nil {
		s.state.monitors.set(instance, res.Monitors)
		s.publishList("monitors", s.state.monitors.all())
	}
	if res.Containers != nil {
		s.state.containers.set(instance, res.Containers)
		s.publishList("containers", s.state.containers.all())
	}
	if res.DNS != nil {
		d := *res.DNS
		d.Name = s.state.name(instance)
		s.state.dns.set(instance, []integrations.DNSStats{d})
		s.publishList("dns", s.state.dns.all())
	}
	if res.Storage != nil {
		s.state.storage.set(instance, res.Storage)
		s.publishList("storage", s.state.storage.all())
	}
	if res.Media != nil {
		m := *res.Media
		m.Instance = instance
		m.Name = s.state.name(instance)
		m.Updated = ts
		s.state.media.set(instance, []integrations.Media{m})
		s.publishList("media", s.state.media.all())
	}
	if res.Values != nil {
		v := integrations.ValueSet{Instance: instance, Name: s.state.name(instance), Source: typ, Values: res.Values, Updated: ts}
		s.state.values.set(instance, []integrations.ValueSet{v})
		s.publishList("values", s.state.values.all())
	}
	if res.Proxy != nil {
		p := *res.Proxy
		p.Instance = instance
		p.Name = s.state.name(instance)
		p.Updated = ts
		if p.Routes == nil {
			p.Routes = []integrations.ProxyRoute{}
		}
		s.state.proxies.set(instance, []integrations.Proxy{p})
		s.publishList("proxies", s.state.proxies.all())
	}
	if res.Tailnet != nil {
		n := *res.Tailnet
		n.Instance = instance
		n.Name = s.state.name(instance)
		n.Source = typ
		n.Updated = ts
		if n.Devices == nil {
			n.Devices = []integrations.TailnetDevice{}
		}
		s.state.tailnets.set(instance, []integrations.Tailnet{n})
		s.publishList("tailnets", s.state.tailnets.all())
	}
	if res.Photos != nil {
		p := *res.Photos
		p.Instance = instance
		p.Name = s.state.name(instance)
		p.Source = typ
		p.Updated = ts
		if p.Users == nil {
			p.Users = []integrations.PhotoUser{}
		}
		if p.Jobs == nil {
			p.Jobs = []integrations.PhotoJob{}
		}
		s.state.photos.set(instance, []integrations.PhotoLibrary{p})
		s.publishList("photos", s.state.photos.all())
	}
}

// Forget implements integrations.Sink.
func (s *Server) Forget(instance string) {
	if s.state.guests.drop(instance) {
		s.publishList("guests", s.state.guests.all())
	}
	if s.state.monitors.drop(instance) {
		s.publishList("monitors", s.state.monitors.all())
	}
	if s.state.containers.drop(instance) {
		s.publishList("containers", s.state.containers.all())
	}
	if s.state.dns.drop(instance) {
		s.publishList("dns", s.state.dns.all())
	}
	if s.state.storage.drop(instance) {
		s.publishList("storage", s.state.storage.all())
	}
	if s.state.media.drop(instance) {
		s.publishList("media", s.state.media.all())
	}
	if s.state.values.drop(instance) {
		s.publishList("values", s.state.values.all())
	}
	if s.state.proxies.drop(instance) {
		s.publishList("proxies", s.state.proxies.all())
	}
	if s.state.tailnets.drop(instance) {
		s.publishList("tailnets", s.state.tailnets.all())
	}
	if s.state.photos.drop(instance) {
		s.publishList("photos", s.state.photos.all())
	}
}

func (s *Server) handleGuests(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"guests": s.state.guests.all()})
}

func (s *Server) handleMonitors(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"monitors": s.state.monitors.all()})
}

func (s *Server) handleContainers(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"containers": s.state.containers.all()})
}

func (s *Server) handleStorage(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"storage": s.state.storage.all()})
}

func (s *Server) handleMedia(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"media": s.state.media.all()})
}

func (s *Server) handleProxies(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"proxies": s.state.proxies.all()})
}

func (s *Server) handleTailnets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"tailnets": s.state.tailnets.all()})
}

func (s *Server) handlePhotos(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"photos": s.state.photos.all()})
}

func (s *Server) handleValues(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"values": s.state.values.all()})
}

func (s *Server) handleDNS(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"dns": s.state.dns.all()})
}

// openSettings decrypts secret fields for use by an instance.
func (s *Server) openSettings(def integrations.Definition, stored map[string]any) (integrations.Settings, error) {
	out := integrations.Settings{}
	for k, v := range stored {
		out[k] = v
	}
	for _, f := range def.Fields {
		if f.Type != integrations.FieldSecret {
			continue
		}
		if v, ok := out[f.Key].(string); ok && v != "" {
			pt, err := s.box.Open(v)
			if err != nil {
				return nil, errors.New("cannot decrypt " + f.Key + ": " + err.Error() + " (was ORBITALE_SECRET_KEY or secret.key changed?)")
			}
			out[f.Key] = pt
		}
	}
	return out, nil
}

func (s *Server) startIntegration(in store.Integration) {
	s.state.setName(in.ID, in.Name)
	def, ok := integrations.Lookup(in.Type)
	if !ok {
		s.mgr.Fail(in.ID, errors.New("unknown integration type "+in.Type))
		return
	}
	if !in.Enabled {
		s.mgr.Disable(in.ID)
		return
	}
	settings, err := s.openSettings(def, in.Settings)
	if err == nil {
		err = def.Validate(settings)
	}
	var inst integrations.Instance
	if err == nil {
		inst, err = def.New(in.ID, settings)
	}
	if err != nil {
		s.mgr.Fail(in.ID, err)
		return
	}
	s.mgr.Start(s.runCtx, in.ID, def, inst, time.Duration(in.IntervalS)*time.Second)
}

// integrationView is what clients see: secrets are replaced by {set:true}.
type integrationView struct {
	store.Integration
	Status integrations.Status `json:"status"`
}

func redact(def integrations.Definition, settings map[string]any) map[string]any {
	out := map[string]any{}
	secret := map[string]bool{}
	for _, f := range def.Fields {
		secret[f.Key] = f.Type == integrations.FieldSecret
	}
	for k, v := range settings {
		if secret[k] {
			str, _ := v.(string)
			out[k] = map[string]bool{"set": str != ""}
			continue
		}
		out[k] = v
	}
	return out
}

func (s *Server) view(in store.Integration) integrationView {
	if def, ok := integrations.Lookup(in.Type); ok {
		in.Settings = redact(def, in.Settings)
	} else {
		in.Settings = map[string]any{}
	}
	return integrationView{Integration: in, Status: s.mgr.Status(in.ID)}
}

func (s *Server) handleIntegrationTypes(w http.ResponseWriter, _ *http.Request) {
	type typeView struct {
		integrations.Definition
		DefaultIntervalS int `json:"defaultIntervalSeconds"`
	}
	out := []typeView{}
	for _, d := range integrations.Definitions() {
		out = append(out, typeView{d, int(d.DefaultInterval.Seconds())})
	}
	writeJSON(w, map[string]any{"types": out})
}

func (s *Server) handleIntegrations(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.Integrations(r.Context())
	if err != nil {
		s.log.Error("list integrations", "err", err)
		httpError(w, http.StatusInternalServerError, "internal error")
		return
	}
	out := make([]integrationView, 0, len(list))
	for _, in := range list {
		out = append(out, s.view(in))
	}
	writeJSON(w, map[string]any{"integrations": out})
}

// integrationInput is the body of create, update and test requests.
type integrationInput struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	Name      string         `json:"name"`
	Settings  map[string]any `json:"settings"`
	IntervalS int            `json:"intervalSeconds"`
	Enabled   *bool          `json:"enabled"`
}

// mergeSettings combines input with the stored instance: a missing key, or
// a secret sent back as {set:true}, keeps its stored value. It returns the
// plaintext settings and the form to store (secrets sealed).
func (s *Server) mergeSettings(def integrations.Definition, in map[string]any, prev *store.Integration) (plain integrations.Settings, sealed map[string]any, err error) {
	plain = integrations.Settings{}
	sealed = map[string]any{}
	var prevPlain integrations.Settings
	if prev != nil {
		if prevPlain, err = s.openSettings(def, prev.Settings); err != nil {
			prevPlain = integrations.Settings{}
		}
	}
	fields := map[string]integrations.Field{}
	for _, f := range def.Fields {
		fields[f.Key] = f
	}
	for k, v := range in {
		f, ok := fields[k]
		if !ok {
			return nil, nil, &integrations.FieldError{Field: k, Reason: "unknown setting"}
		}
		if f.Type == integrations.FieldSecret {
			if _, keep := v.(map[string]any); keep || v == nil {
				continue // filled from prev below
			}
		}
		if str, ok := v.(string); ok {
			v = strings.TrimSpace(str)
		}
		plain[k] = v
	}
	// Keys left out keep their stored value, so an update can send only
	// what changed (e.g. just "enabled"). Clearing a field means sending "".
	for _, f := range def.Fields {
		if _, ok := plain[f.Key]; ok || prevPlain == nil {
			continue
		}
		if v, ok := prevPlain[f.Key]; ok {
			plain[f.Key] = v
		}
	}
	if err := def.Validate(plain); err != nil {
		return nil, nil, err
	}
	for k, v := range plain {
		if fields[k].Type == integrations.FieldSecret {
			str, _ := v.(string)
			if v, err = s.box.Seal(str); err != nil {
				return nil, nil, err
			}
		}
		sealed[k] = v
	}
	return plain, sealed, nil
}

func (s *Server) inputError(w http.ResponseWriter, err error) {
	if fe, ok := integrations.AsFieldError(err); ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"error": fe.Error(), "field": fe.Field, "reason": fe.Reason})
		return
	}
	httpError(w, http.StatusBadRequest, err.Error())
}

func (s *Server) prevFor(r *http.Request, id string) (*store.Integration, error) {
	if id == "" {
		return nil, nil
	}
	prev, err := s.store.Integration(r.Context(), id)
	if err != nil {
		return nil, err
	}
	return &prev, nil
}

func (s *Server) handleIntegrationTest(w http.ResponseWriter, r *http.Request) {
	var body integrationInput
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	def, ok := integrations.Lookup(body.Type)
	if !ok {
		httpError(w, http.StatusBadRequest, "unknown integration type")
		return
	}
	prev, err := s.prevFor(r, body.ID)
	if err != nil {
		httpError(w, http.StatusNotFound, "integration not found")
		return
	}
	plain, _, err := s.mergeSettings(def, body.Settings, prev)
	if err != nil {
		s.inputError(w, err)
		return
	}
	id := body.ID
	if id == "" {
		id = "test"
	}
	inst, err := def.New(id, plain)
	if err != nil {
		s.inputError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), testTimeout)
	defer cancel()
	res, err := inst.Test(ctx)
	if err != nil {
		out := map[string]any{"ok": false, "error": err.Error()}
		var cert *integrations.ErrUntrustedCert
		if errors.As(err, &cert) {
			out["untrustedCert"] = map[string]any{"fingerprint": cert.Fingerprint, "subject": cert.Subject, "issuer": cert.Issuer, "selfSigned": cert.SelfSigned}
		}
		if fe, ok := integrations.AsFieldError(err); ok {
			out["field"] = fe.Field
		}
		writeJSON(w, out)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "result": res})
}

func newID(typ string) string {
	b := make([]byte, 3)
	rand.Read(b) //nolint:errcheck
	return typ + "-" + hex.EncodeToString(b)
}

func (s *Server) handleIntegrationSave(w http.ResponseWriter, r *http.Request) {
	var body integrationInput
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "bad JSON: "+err.Error())
		return
	}
	id := r.PathValue("id")
	prev, err := s.prevFor(r, id)
	if err != nil {
		httpError(w, http.StatusNotFound, "integration not found")
		return
	}
	if prev != nil {
		body.Type = prev.Type // the type of an instance never changes
	}
	def, ok := integrations.Lookup(body.Type)
	if !ok {
		httpError(w, http.StatusBadRequest, "unknown integration type")
		return
	}
	_, sealed, err := s.mergeSettings(def, body.Settings, prev)
	if err != nil {
		s.inputError(w, err)
		return
	}
	interval := time.Duration(body.IntervalS) * time.Second
	if body.IntervalS == 0 {
		interval = def.DefaultInterval
	}
	if interval < minInterval || interval > maxInterval {
		s.inputError(w, &integrations.FieldError{Field: "intervalSeconds", Reason: "must be between 5 and 3600 seconds"})
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = def.Name
	}
	if len(name) > 80 {
		s.inputError(w, &integrations.FieldError{Field: "name", Reason: "must be at most 80 characters"})
		return
	}
	now := s.now().Unix()
	in := store.Integration{ID: newID(def.Type), Type: def.Type, Name: name, Settings: sealed,
		IntervalS: int(interval.Seconds()), Enabled: true, Created: now, Updated: now}
	if prev != nil {
		in.ID, in.Created, in.Enabled = prev.ID, prev.Created, prev.Enabled
	}
	if body.Enabled != nil {
		in.Enabled = *body.Enabled
	}
	if err := s.store.SaveIntegration(r.Context(), in); err != nil {
		s.log.Error("save integration", "err", err)
		httpError(w, http.StatusInternalServerError, "could not save")
		return
	}
	s.log.Info("integration saved", "id", in.ID, "type", in.Type, "enabled", in.Enabled)
	s.startIntegration(in)
	code := http.StatusOK
	if prev == nil {
		code = http.StatusCreated
	}
	writeJSONStatus(w, code, s.view(in))
}

func (s *Server) handleIntegrationDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.DeleteIntegration(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			httpError(w, http.StatusNotFound, "integration not found")
			return
		}
		httpError(w, http.StatusInternalServerError, "could not delete")
		return
	}
	s.mgr.Remove(id)
	s.log.Info("integration deleted", "id", id)
	w.WriteHeader(http.StatusNoContent)
}

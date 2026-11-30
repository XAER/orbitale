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

// guestState holds the latest guests per integration instance.
type guestState struct {
	mu   sync.RWMutex
	byID map[string][]integrations.Guest
}

func (g *guestState) set(instance string, gs []integrations.Guest) {
	g.mu.Lock()
	g.byID[instance] = gs
	g.mu.Unlock()
}

func (g *guestState) drop(instance string) {
	g.mu.Lock()
	delete(g.byID, instance)
	g.mu.Unlock()
}

func (g *guestState) all() []integrations.Guest {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := []integrations.Guest{}
	for _, gs := range g.byID {
		out = append(out, gs...)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Node != out[j].Node {
			return out[i].Node < out[j].Node
		}
		return out[i].Name < out[j].Name
	})
	return out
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
		snap := s.live.Apply(hb.Name, b)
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
		s.guests.set(instance, res.Guests)
		s.publishGuests()
	}
}

// Forget implements integrations.Sink.
func (s *Server) Forget(instance string) {
	s.guests.drop(instance)
	s.publishGuests()
}

func (s *Server) publishGuests() {
	if data, err := json.Marshal(map[string]any{"guests": s.guests.all()}); err == nil {
		s.hub.Publish(Event{Name: "guests", Data: data})
	}
}

func (s *Server) handleGuests(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"guests": s.guests.all()})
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
			out["untrustedCert"] = map[string]string{"fingerprint": cert.Fingerprint, "subject": cert.Subject}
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

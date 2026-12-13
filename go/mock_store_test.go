package rbacbootstrap

import (
	"errors"
	"sort"
	"sync"
)

type recordedCall struct {
	name  string
	value any
}

type baseStore struct {
	mu               sync.Mutex
	calls            []recordedCall
	schemas          map[string]map[string]any
	order            []string
	listCalls        int
	registerCalls    int
	failRbac         error
	failExempt       error
	failDeny         error
	failUnconfigured error
	failList         error
	failRegisterAt   int
	registerErr      error
}

func newBaseStore() *baseStore {
	return &baseStore{schemas: map[string]map[string]any{}}
}

func (s *baseStore) record(name string, value any) {
	s.calls = append(s.calls, recordedCall{name: name, value: value})
}

func (s *baseStore) SetRbac(policy map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record("setRbac", policy)
	return s.failRbac
}

func (s *baseStore) SetExemptRoles(roles []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record("setExemptRoles", roles)
	return s.failExempt
}

func (s *baseStore) SetDenyWriteRoles(roles []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record("setDenyWriteRoles", roles)
	return s.failDeny
}

func (s *baseStore) SetUnconfiguredPolicy(policy string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record("setUnconfiguredPolicy", policy)
	return s.failUnconfigured
}

func (s *baseStore) ListSchemas() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listCalls++
	if s.failList != nil {
		return nil, s.failList
	}
	names := append([]string(nil), s.order...)
	return names, nil
}

func (s *baseStore) SchemaDefinition(name string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defn, ok := s.schemas[name]
	if !ok {
		return nil, errors.New("schema 不存在: " + name)
	}
	return deepCopyMap(defn), nil
}

func (s *baseStore) Register(defn map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.registerCalls++
	if s.failRegisterAt > 0 && s.registerCalls == s.failRegisterAt {
		return s.registerErr
	}
	s.installLocked(defn)
	return nil
}

func (s *baseStore) installLocked(defn map[string]any) {
	name := defn["name"].(string)
	if _, exists := s.schemas[name]; !exists {
		s.order = append(s.order, name)
	}
	s.schemas[name] = deepCopyMap(defn)
}

func (s *baseStore) snapshotCalls() []recordedCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedCall(nil), s.calls...)
}

func (s *baseStore) has(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.schemas[name]
	return ok
}

func (s *baseStore) resetFailures() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failRbac = nil
	s.failExempt = nil
	s.failDeny = nil
	s.failUnconfigured = nil
	s.failList = nil
	s.failRegisterAt = 0
	s.registerErr = nil
}

type mockStore struct {
	*baseStore
	failUnregister bool
}

func newMockStore() *mockStore {
	return &mockStore{baseStore: newBaseStore()}
}

func (s *mockStore) Unregister(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.record("unregister", name)
	if s.failUnregister {
		return errors.New("补偿失败")
	}
	delete(s.schemas, name)
	for i, existing := range s.order {
		if existing == name {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	return nil
}

type hasStore struct{ *mockStore }

func (s *hasStore) Has(name string) bool { return s.has(name) }

type hasErrorStore struct {
	*mockStore
	err error
}

func (s *hasErrorStore) Has(name string) (bool, error) {
	if s.err != nil {
		return false, s.err
	}
	return s.has(name), nil
}

type batchStore struct {
	*mockStore
	batchErr   error
	batchCalls [][]string
}

func (s *batchStore) RegisterBatch(items []BatchItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = item.Defn["name"].(string)
	}
	s.record("registerBatch", names)
	s.batchCalls = append(s.batchCalls, names)
	if s.batchErr != nil {
		return s.batchErr
	}
	for _, item := range items {
		s.installLocked(item.Defn)
	}
	return nil
}

type closerStore struct {
	*mockStore
	closed int
	err    error
}

func (s *closerStore) Close() error {
	s.closed++
	return s.err
}

type missingDenyStore struct{}

func (missingDenyStore) SetRbac(map[string]any) error       { return nil }
func (missingDenyStore) SetExemptRoles([]string) error      { return nil }
func (missingDenyStore) SetUnconfiguredPolicy(string) error { return nil }

func sortedNames[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

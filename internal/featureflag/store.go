package featureflag

type Store interface {
	Enabled(flag string) bool
}

type StaticStore struct {
	defaultOn bool
	flags     map[string]bool
}

func NewStatic(defaultOn bool) *StaticStore {
	return &StaticStore{
		defaultOn: defaultOn,
		flags:     map[string]bool{},
	}
}

func (s *StaticStore) Set(flag string, enabled bool) {
	s.flags[flag] = enabled
}

func (s *StaticStore) Enabled(flag string) bool {
	if v, ok := s.flags[flag]; ok {
		return v
	}
	return s.defaultOn
}

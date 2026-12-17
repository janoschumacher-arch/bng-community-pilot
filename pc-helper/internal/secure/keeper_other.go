//go:build !windows

package secure

// NewKeeper keeps the token in memory only. Without Windows and DPAPI a file
// would hold the token unprotected, so nothing is written to disk.
func NewKeeper(string) Keeper { return &memoryKeeper{} }

type memoryKeeper struct {
	data []byte
}

func (m *memoryKeeper) Load() ([]byte, error) {
	if len(m.data) == 0 {
		return nil, nil
	}
	return append([]byte(nil), m.data...), nil
}

func (m *memoryKeeper) Save(data []byte) error {
	m.data = append([]byte(nil), data...)
	return nil
}

func (m *memoryKeeper) Clear() error {
	m.data = nil
	return nil
}

func (m *memoryKeeper) Kind() string {
	return "nur im Arbeitsspeicher; auf diesem System wird kein Token gespeichert"
}

package xconfigjson_test

import (
	"testing"
	"time"

	"github.com/sxwebdev/xconfig/decoders/xconfigjson"
)

func TestJSONv2Fields(t *testing.T) {
	t.Parallel()
	type config struct {
		Host    string        `json:"db_host"`
		Port    int           `json:"port,string"`
		Timeout time.Duration `json:"timeout"`
		ID      [3]byte       `json:"id"`
		Enabled bool          `json:"enabled"`
	}
	got := config{Enabled: true}
	input := []byte(`{"db_host":"db","DB_HOST":"ignored","port":"5432","timeout":1500000000,"id":"AQID","enabled":null}`)
	if err := xconfigjson.New().Unmarshal(input, &got); err != nil {
		t.Fatal(err)
	}
	want := config{Host: "db", Port: 5432, Timeout: 1500 * time.Millisecond, ID: [3]byte{1, 2, 3}}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestRejectInvalidInput(t *testing.T) {
	t.Parallel()
	for _, input := range []string{`{"port":`, `{"port":256}`, `{} {}`, `{"port":1,"port":2}`, "{\"name\":\"\xff\"}"} {
		var cfg struct {
			Port uint8 `json:"port"`
		}
		if err := xconfigjson.New().Unmarshal([]byte(input), &cfg); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

package dialcache_test

import (
	. "github.com/lan17/DialCache/go"
	"math"
	"testing"
)

func TestNormalizeArgsKeepsExactIntegers(t *testing.T) {
	type tenantID int64
	type shardID uint64
	cases := []struct {
		name     string
		value    any
		expected string
	}{
		{"int64 beyond 2^53", int64(9007199254740993), "9007199254740993"},
		{"negative int64 beyond 2^53", int64(-9007199254740993), "-9007199254740993"},
		{"minimum int64", int64(math.MinInt64), "-9223372036854775808"},
		{"maximum uint64", uint64(math.MaxUint64), "18446744073709551615"},
		{"named int64", tenantID(1234567890123456789), "1234567890123456789"},
		{"named uint64", shardID(1234567890123456789), "1234567890123456789"},
		{"small int", -7, "-7"},
		{"zero", uint8(0), "0"},
		{"float stays a JavaScript number", float64(1 << 60), "1152921504606847000"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, err := NormalizeArgs(map[string]any{"tenant": test.value})
			if err != nil || len(got) != 1 || got[0] != [2]string{"tenant", test.expected} {
				t.Fatalf("got %v, %v; want %q", got, err, test.expected)
			}
		})
	}
}

func TestAdjacentLargeIntegerArgsHaveDistinctKeys(t *testing.T) {
	key := func(tenant int64) string {
		t.Helper()
		args, err := NormalizeArgs(map[string]any{"tenant": tenant})
		if err != nil {
			t.Fatal(err)
		}
		logical, _, _, err := Identity{Namespace: "app", KeyType: "user", ID: "1", UseCase: "Get", Args: args}.Keys()
		if err != nil {
			t.Fatal(err)
		}
		return logical
	}
	if first, second := key(1<<53), key(1<<53+1); first == second {
		t.Fatalf("different tenants share the key %q", first)
	}
}

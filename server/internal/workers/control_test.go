package workers

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

//go:embed testdata/control-status.json
var goldenStatus []byte

// TestControlStatusGolden decodes the status every field of which the
// golden file fills, as the Mac and Windows apps' tests decode the same
// file, and writes it back the same: the three sides can't drift.
func TestControlStatusGolden(t *testing.T) {
	dec := json.NewDecoder(bytes.NewReader(goldenStatus))
	dec.DisallowUnknownFields()
	var st ControlStatus
	if err := dec.Decode(&st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if empty := emptyFields(reflect.ValueOf(st), "status"); len(empty) > 0 {
		t.Errorf("the golden status leaves out %v: fill every field, so each side decodes it", empty)
	}
	if !slices.Contains(WorkerStates, st.State) || !slices.Contains(SetupErrors, st.Error) {
		t.Errorf("state %q or error %q is not one the apps know", st.State, st.Error)
	}
	out, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(append(out, '\n'), goldenStatus) {
		t.Errorf("the status doesn't encode as the golden file has it:\n%s", out)
	}
}

// emptyFields names the fields of v left at their zero value, nested
// structs' too.
func emptyFields(v reflect.Value, path string) []string {
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return []string{path}
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct || v.Type().PkgPath() == "time" {
		if v.IsZero() {
			return []string{path}
		}
		return nil
	}
	var out []string
	for i := range v.NumField() {
		out = append(out, emptyFields(v.Field(i), path+"."+v.Type().Field(i).Name)...)
	}
	return out
}

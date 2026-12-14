package service_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"asx/internal/install"
	"asx/internal/model"
	"asx/internal/remote"
	"asx/internal/service"
	"asx/internal/store"
)

var update = flag.Bool("update", false, "rewrite the Desktop reply fixture")

const repliesFixture = "../../frontend/tests/fixtures/desktop-replies.json"

var sampleOf = map[reflect.Type]any{
	reflect.TypeFor[model.ItemKind]():         model.ItemToolCall,
	reflect.TypeFor[model.AttachmentKind]():   model.AttachmentImage,
	reflect.TypeFor[store.SearchField]():      store.FieldAssistant,
	reflect.TypeFor[install.State]():          install.Outdated,
	reflect.TypeFor[remote.HostState]():       remote.HostRunning,
	reflect.TypeFor[remote.DeviceStatus]():    remote.DeviceWaiting,
	reflect.TypeFor[service.MachineProblem](): service.ProblemNoAnswer,
	reflect.TypeFor[time.Time]():              time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
}

func TestEveryDesktopReplyIsInTheFrontendFixture(t *testing.T) {
	replies := map[string]any{}
	desktop := reflect.TypeFor[*service.Desktop]()
	errorType := reflect.TypeFor[error]()
	for i := range desktop.NumMethod() {
		m := desktop.Method(i)
		var reply any
		for j := range m.Type.NumOut() {
			if out := m.Type.Out(j); out != errorType {
				v, err := sample(out)
				if err != nil {
					t.Fatalf("%s: %v", m.Name, err)
				}
				reply = v.Interface()
			}
		}
		replies[m.Name] = reply
	}
	got, err := json.MarshalIndent(replies, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.MkdirAll(filepath.Dir(repliesFixture), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(repliesFixture, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(repliesFixture)
	if err != nil {
		t.Fatalf("%v; go test ./internal/service -run %s -update writes it", err, t.Name())
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is out of date; go test ./internal/service -run %s -update rewrites it, then run the frontend tests", repliesFixture, t.Name())
	}
}

func TestSamplesFillEveryFieldAndRefuseTypesWithoutJSONShape(t *testing.T) {
	type inner struct{ N *int }
	type reply struct {
		S      string
		Kind   model.ItemKind
		Ptr    *inner
		List   []inner
		Bytes  []byte
		hidden string
	}
	v, err := sample(reflect.TypeFor[reply]())
	if err != nil {
		t.Fatal(err)
	}
	got := v.Interface().(reply)
	if got.S == "" || got.Kind != model.ItemToolCall || got.Ptr == nil || got.Ptr.N == nil || len(got.List) != 1 || len(got.Bytes) == 0 || got.hidden != "" {
		t.Fatalf("sample %+v", got)
	}
	if _, err := sample(reflect.TypeFor[struct{ F func() }]()); err == nil {
		t.Fatal("a func field was sampled")
	}
}

func sample(t reflect.Type) (reflect.Value, error) {
	if v, ok := sampleOf[t]; ok {
		return reflect.ValueOf(v), nil
	}
	v := reflect.New(t).Elem()
	switch t.Kind() {
	case reflect.String:
		v.SetString("example")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int64, reflect.Int32:
		v.SetInt(1)
	case reflect.Pointer:
		inner, err := sample(t.Elem())
		if err != nil {
			return v, err
		}
		p := reflect.New(t.Elem())
		p.Elem().Set(inner)
		v.Set(p)
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			v.SetBytes([]byte("png"))
			break
		}
		inner, err := sample(t.Elem())
		if err != nil {
			return v, err
		}
		v.Set(reflect.Append(v, inner))
	case reflect.Struct:
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			inner, err := sample(f.Type)
			if err != nil {
				return v, fmt.Errorf("%s.%s: %w", t.Name(), f.Name, err)
			}
			v.Field(i).Set(inner)
		}
	default:
		return v, fmt.Errorf("no sample for %s", t)
	}
	return v, nil
}

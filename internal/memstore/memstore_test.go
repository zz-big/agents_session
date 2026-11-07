package memstore_test

import (
	"testing"

	"asx/internal/memstore"
	"asx/internal/store"
	"asx/internal/store/storetest"
)

func TestContract(t *testing.T) {
	storetest.Run(t, func(*testing.T) store.Store { return memstore.New() })
}

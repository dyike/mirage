package credentials

import "testing"

func TestKeychainBindings(t *testing.T) {
	if err := loadKeychain(); err != nil {
		t.Fatal(err)
	}
	values, release := keychainQuery("mirage-test-unwritten")
	defer release()
	query := keychainDictionary(values)
	if query == 0 {
		t.Fatal("could not construct native query")
	}
	keychain.release(query)
}

package credentials

type Vault interface {
	Get(string) (string, error)
	Set(string, string) error
	Delete(string) error
}

package api

// Management gives installation routes access to credential views.
type Management interface {
	Clear(id string) error
	Create(in CredentialInput) (CredentialView, error)
	Get(id string) (CredentialView, error)
	List() ([]CredentialView, error)
	Remove(id string) error
	Revoke(id string) error
	Update(id string, in CredentialInput) (CredentialView, error)
}

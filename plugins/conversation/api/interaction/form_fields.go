package interaction

//grasp:enum
type FormFieldType string

const (
	FormFieldTypeUnset FormFieldType = ""
	FormFieldTypeText  FormFieldType = "text"
	FormFieldTypeURL   FormFieldType = "url"
)

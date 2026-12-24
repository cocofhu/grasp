package message

import "github.com/cocofhu/grasp/plugins/conversation/api/interaction"

type FormFieldType = interaction.FormFieldType

const (
	FormFieldTypeUnset = interaction.FormFieldTypeUnset
	FormFieldTypeText  = interaction.FormFieldTypeText
	FormFieldTypeURL   = interaction.FormFieldTypeURL
)

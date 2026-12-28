// Package messages owns the conversation plugin translations.
package messages

import (
	"embed"

	"github.com/cocofhu/grasp/kernel/i18n"
)

//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

var (
	AnnotationApplyHint                                    = catalog.Key("annotation.apply_hint")
	AnnotationAttachments                                  = catalog.Key("annotation.attachments")
	AnnotationBound                                        = catalog.Key("annotation.bound")
	AnnotationExcerpt                                      = catalog.Key("annotation.excerpt")
	AnnotationHeader                                       = catalog.Key("annotation.header")
	AnnotationImages                                       = catalog.Key("annotation.images")
	AnnotationKindElement                                  = catalog.Key("annotation.kind_element")
	AnnotationKindField                                    = catalog.Key("annotation.kind_field")
	AnnotationNoteBelow                                    = catalog.Key("annotation.note_below")
	AnnotationPageURL                                      = catalog.Key("annotation.page_url")
	AnnotationPickTag                                      = catalog.Key("annotation.pick_tag")
	AnnotationPickTagText                                  = catalog.Key("annotation.pick_tag_text")
	AnnotationPickText                                     = catalog.Key("annotation.pick_text")
	AnnotationTruncated                                    = catalog.Key("annotation.truncated")
	AnnotationUnbound                                      = catalog.Key("annotation.unbound")
	CommonListSeparator                                    = catalog.Key("common.list_separator")
	HistoryUnavailable                                     = catalog.Key("history.unavailable")
	StatusRestartStopped                                   = catalog.Key("status.restart_stopped")
	StatusTurnFailed                                       = catalog.Key("status.turn_failed")
	StatusTurnPanicked                                     = catalog.Key("status.turn_panicked")
	ToolSpecAskForm                                        = catalog.Key("tool_spec.ask_form")
	ToolSpecAskFormFields                                  = catalog.Key("tool_spec.ask_form_fields")
	ToolSpecAskFormFieldsItemLabel                         = catalog.Key("tool_spec.ask_form_fields_item_label")
	ToolSpecAskFormFieldsItemName                          = catalog.Key("tool_spec.ask_form_fields_item_name")
	ToolSpecAskFormFieldsItemPlaceholder                   = catalog.Key("tool_spec.ask_form_fields_item_placeholder")
	ToolSpecAskFormFieldsItemRequired                      = catalog.Key("tool_spec.ask_form_fields_item_required")
	ToolSpecAskFormFieldsItemType                          = catalog.Key("tool_spec.ask_form_fields_item_type")
	ToolSpecAskFormFieldsItemValue                         = catalog.Key("tool_spec.ask_form_fields_item_value")
	ToolSpecAskFormFieldsItemWhy                           = catalog.Key("tool_spec.ask_form_fields_item_why")
	ToolSpecAskFormTitle                                   = catalog.Key("tool_spec.ask_form_title")
	ToolSpecAskQuestion                                    = catalog.Key("tool_spec.ask_question")
	ToolSpecAskQuestionQuestions                           = catalog.Key("tool_spec.ask_question_questions")
	ToolSpecAskQuestionQuestionsItemAllowMultiple          = catalog.Key("tool_spec.ask_question_questions_item_allowMultiple")
	ToolSpecAskQuestionQuestionsItemID                     = catalog.Key("tool_spec.ask_question_questions_item_id")
	ToolSpecAskQuestionQuestionsItemOptions                = catalog.Key("tool_spec.ask_question_questions_item_options")
	ToolSpecAskQuestionQuestionsItemOptionsItemDemoHtml    = catalog.Key("tool_spec.ask_question_questions_item_options_item_demoHtml")
	ToolSpecAskQuestionQuestionsItemOptionsItemID          = catalog.Key("tool_spec.ask_question_questions_item_options_item_id")
	ToolSpecAskQuestionQuestionsItemOptionsItemLabel       = catalog.Key("tool_spec.ask_question_questions_item_options_item_label")
	ToolSpecAskQuestionQuestionsItemOptionsItemRecommended = catalog.Key("tool_spec.ask_question_questions_item_options_item_recommended")
	ToolSpecAskQuestionQuestionsItemPrompt                 = catalog.Key("tool_spec.ask_question_questions_item_prompt")
	ToolAskFormInvalid                                     = catalog.Key("tools.ask_form_invalid")
	ToolAskFormOk                                          = catalog.Key("tools.ask_form_ok")
	ToolAskQuestionInvalid                                 = catalog.Key("tools.ask_question_invalid")
	ToolAskQuestionOk                                      = catalog.Key("tools.ask_question_ok")
	ToolGetHistoryCursor                                   = catalog.Key("tools.get_history_cursor")
	ToolGetHistoryDescription                              = catalog.Key("tools.get_history_description")
)

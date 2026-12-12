package conversationwire

import "github.com/cocofhu/grasp/internal/models"

// Input and Annotation are embedded message values shared by the workflow and
// Solo transports.
type Input = models.CompositeText
type Image = models.PromptImage
type Annotation = models.ReactAnnotation

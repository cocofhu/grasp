package services

import "github.com/cocofhu/grasp/internal/archguard/testdata/project/internal/base"

type Worker struct{}

func (Worker) Run() {
	var _ []base.ForeignRow
}

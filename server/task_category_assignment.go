package server

import (
	"fmt"
	"log"
	"strings"

	"github.com/LCUstiEcho/suncrow/db"
)

type newTaskCategoryAssignment struct {
	CategoryID        *int64
	Source            string
	Confidence        *float64
	Reason            string
	ClassifierVersion string
}

func (s *Server) autoTaskCategory(name, description, goal string) newTaskCategoryAssignment {
	classification, ok := classifyTaskCategory(name, description, goal)
	if !ok {
		return newTaskCategoryAssignment{
			Source:            db.TaskCategorySourceUncategorized,
			Reason:            "未命中可靠分类规则",
			ClassifierVersion: taskCategoryClassifierVersion,
		}
	}
	category, err := s.m.pg.GetTaskCategoryBySystemKey(classification.Key)
	if err != nil || category == nil {
		log.Printf("[task-category] auto classification key %q unavailable: %v", classification.Key, err)
		return newTaskCategoryAssignment{
			Source:            db.TaskCategorySourceUncategorized,
			Reason:            "系统任务分类不可用",
			ClassifierVersion: taskCategoryClassifierVersion,
		}
	}
	id := category.ID
	confidence := classification.Confidence
	return newTaskCategoryAssignment{
		CategoryID:        &id,
		Source:            db.TaskCategorySourceAuto,
		Confidence:        &confidence,
		Reason:            classification.Reason,
		ClassifierVersion: taskCategoryClassifierVersion,
	}
}

func (s *Server) explicitTaskCategoryBySystemKey(systemKey, source string) (newTaskCategoryAssignment, error) {
	systemKey = strings.ToLower(strings.TrimSpace(systemKey))
	if systemKey == "" {
		return newTaskCategoryAssignment{}, fmt.Errorf("category key is required")
	}
	category, err := s.m.pg.GetTaskCategoryBySystemKey(systemKey)
	if err != nil {
		return newTaskCategoryAssignment{}, err
	}
	id := category.ID
	return newTaskCategoryAssignment{
		CategoryID: &id,
		Source:     source,
	}, nil
}

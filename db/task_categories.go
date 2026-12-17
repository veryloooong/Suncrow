package db

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

const MaxTaskCategoryNameRunes = 80

// MaxTaskCategoryBatchSize bounds one batch move so a single request cannot lock
// an unbounded number of task rows.
const MaxTaskCategoryBatchSize = 100

const (
	TaskCategoryKeyComprehensive     = "comprehensive"
	TaskCategoryKeyAssetDiscovery    = "asset_discovery"
	TaskCategoryKeyVulnerabilityTest = "vulnerability_testing"
	TaskCategoryKeyInternalPentest   = "internal_pentest"
)

const (
	TaskCategorySourceUncategorized = "uncategorized"
	TaskCategorySourceAuto          = "auto"
	TaskCategorySourceManual        = "manual"
	TaskCategorySourceAgent         = "agent"
)

type DefaultTaskCategory struct {
	SystemKey string
	Name      string
	SortOrder int
}

var DefaultTaskCategories = []DefaultTaskCategory{
	{TaskCategoryKeyComprehensive, "综合渗透", 10},
	{TaskCategoryKeyAssetDiscovery, "资产发现", 20},
	{TaskCategoryKeyVulnerabilityTest, "漏洞测试", 30},
	{TaskCategoryKeyInternalPentest, "内网渗透", 40},
}

var (
	ErrTaskCategoryInvalid      = errors.New("invalid task category")
	ErrTaskCategoryNameConflict = errors.New("task category name already exists")
	ErrTaskCategoryNotFound     = errors.New("task category not found")
	ErrTaskCategoryTaskNotFound = errors.New("task not found")
	ErrTaskCategorySystemOwned  = errors.New("system task category cannot be deleted")
)

// TaskCategory is a globally reusable task grouping label.
type TaskCategory struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	NKey      string    `json:"-"`
	SystemKey string    `json:"system_key,omitempty"`
	IsSystem  bool      `json:"is_system"`
	SortOrder int       `json:"sort_order"`
	TaskCount int       `json:"task_count"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

const taskCategoryCols = `category.id, category.name, category.nkey,
       COALESCE(category.system_key,''), category.is_system, category.sort_order,
       count(task.id) FILTER (WHERE task.deleted_at IS NULL),
       category.created_at, category.updated_at`

func scanTaskCategory(row interface{ Scan(...any) error }) (TaskCategory, error) {
	var category TaskCategory
	err := row.Scan(&category.ID, &category.Name, &category.NKey, &category.SystemKey, &category.IsSystem, &category.SortOrder, &category.TaskCount, &category.CreatedAt, &category.UpdatedAt)
	return category, err
}

func normalizeTaskCategoryName(name string) (string, string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return "", "", fmt.Errorf("%w: name is required", ErrTaskCategoryInvalid)
	}
	if utf8.RuneCountInString(name) > MaxTaskCategoryNameRunes {
		return "", "", fmt.Errorf("%w: name exceeds %d characters", ErrTaskCategoryInvalid, MaxTaskCategoryNameRunes)
	}
	nkey := strings.ToLower(name)
	if nkey == "未分类" || nkey == "uncategorized" {
		return "", "", fmt.Errorf("%w: name is reserved", ErrTaskCategoryInvalid)
	}
	return name, nkey, nil
}

func validTaskCategorySource(source string) bool {
	switch source {
	case TaskCategorySourceUncategorized, TaskCategorySourceAuto, TaskCategorySourceManual, TaskCategorySourceAgent:
		return true
	default:
		return false
	}
}

func taskCategoryUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (d *DB) CreateTaskCategory(name string) (*TaskCategory, error) {
	name, nkey, err := normalizeTaskCategoryName(name)
	if err != nil {
		return nil, err
	}
	category, err := scanTaskCategory(d.QueryRow(`
WITH inserted AS (
    INSERT INTO task_categories(name, nkey)
    VALUES ($1,$2)
    ON CONFLICT (nkey) DO NOTHING
    RETURNING *
)
SELECT inserted.id, inserted.name, inserted.nkey, COALESCE(inserted.system_key,''),
       inserted.is_system, inserted.sort_order, 0, inserted.created_at, inserted.updated_at
FROM inserted`, name, nkey))
	if err == sql.ErrNoRows {
		return nil, ErrTaskCategoryNameConflict
	}
	if err != nil {
		return nil, err
	}
	return &category, nil
}

func (d *DB) ListTaskCategories() ([]*TaskCategory, error) {
	rows, err := d.Query(`
SELECT ` + taskCategoryCols + `
FROM task_categories category
LEFT JOIN tasks task ON task.category_id=category.id
GROUP BY category.id
ORDER BY category.is_system DESC, category.sort_order, category.name, category.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	categories := []*TaskCategory{}
	for rows.Next() {
		category, err := scanTaskCategory(rows)
		if err != nil {
			return nil, err
		}
		categories = append(categories, &category)
	}
	return categories, rows.Err()
}

func (d *DB) GetTaskCategory(id int64) (*TaskCategory, error) {
	category, err := scanTaskCategory(d.QueryRow(`
SELECT `+taskCategoryCols+`
FROM task_categories category
LEFT JOIN tasks task ON task.category_id=category.id
WHERE category.id=$1
GROUP BY category.id`, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &category, nil
}

func (d *DB) GetTaskCategoryBySystemKey(systemKey string) (*TaskCategory, error) {
	systemKey = strings.TrimSpace(systemKey)
	if systemKey == "" {
		return nil, ErrTaskCategoryNotFound
	}
	category, err := scanTaskCategory(d.QueryRow(`
SELECT `+taskCategoryCols+`
FROM task_categories category
LEFT JOIN tasks task ON task.category_id=category.id
WHERE category.system_key=$1
GROUP BY category.id`, systemKey))
	if err == sql.ErrNoRows {
		return nil, ErrTaskCategoryNotFound
	}
	if err != nil {
		return nil, err
	}
	return &category, nil
}

func (d *DB) RenameTaskCategory(id int64, name string) (*TaskCategory, error) {
	name, nkey, err := normalizeTaskCategoryName(name)
	if err != nil {
		return nil, err
	}
	category, err := scanTaskCategory(d.QueryRow(`
WITH updated AS (
    UPDATE task_categories SET name=$2, nkey=$3 WHERE id=$1 RETURNING *
)
SELECT updated.id, updated.name, updated.nkey,
       COALESCE(updated.system_key,''), updated.is_system, updated.sort_order,
       (SELECT count(*) FROM tasks WHERE category_id=updated.id AND deleted_at IS NULL),
       updated.created_at, updated.updated_at
FROM updated`, id, name, nkey))
	if err == sql.ErrNoRows {
		return nil, ErrTaskCategoryNotFound
	}
	if taskCategoryUniqueViolation(err) {
		return nil, ErrTaskCategoryNameConflict
	}
	if err != nil {
		return nil, err
	}
	return &category, nil
}

// DeleteTaskCategory moves affected tasks to the uncategorized bucket through
// the tasks.category_id ON DELETE SET NULL foreign key.
func (d *DB) DeleteTaskCategory(id int64) (bool, error) {
	tx, err := d.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck
	var isSystem bool
	err = tx.QueryRow(`SELECT is_system FROM task_categories WHERE id=$1 FOR UPDATE`, id).Scan(&isSystem)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if isSystem {
		return false, ErrTaskCategorySystemOwned
	}
	if _, err := tx.Exec(`
UPDATE tasks SET category_id=NULL, category_source=$2, category_confidence=NULL,
       category_reason='', category_classifier_version='', category_classified_at=now()
WHERE category_id=$1`, id, TaskCategorySourceUncategorized); err != nil {
		return false, err
	}
	result, err := tx.Exec(`DELETE FROM task_categories WHERE id=$1 AND is_system=false`, id)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return rows > 0, nil
}

// SetTaskCategory updates one live task. A nil category means uncategorized.
func (d *DB) SetTaskCategory(taskID int64, categoryID *int64) (*TaskCategory, error) {
	if categoryID == nil {
		result, err := d.Exec(`
UPDATE tasks SET category_id=NULL, category_source=$2, category_confidence=NULL,
       category_reason='', category_classifier_version='', category_classified_at=now()
WHERE id=$1 AND deleted_at IS NULL`, taskID, TaskCategorySourceUncategorized)
		if err != nil {
			return nil, err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return nil, err
		}
		if rows == 0 {
			return nil, ErrTaskCategoryTaskNotFound
		}
		return nil, nil
	}
	if *categoryID <= 0 {
		return nil, fmt.Errorf("%w: category id must be positive", ErrTaskCategoryInvalid)
	}
	category, err := scanTaskCategory(d.QueryRow(`
WITH selected AS (
    SELECT * FROM task_categories WHERE id=$2
), updated AS (
    UPDATE tasks SET category_id=$2, category_source=$3, category_confidence=NULL,
           category_reason='', category_classifier_version='', category_classified_at=now()
    WHERE id=$1 AND deleted_at IS NULL AND EXISTS (SELECT 1 FROM selected)
    RETURNING id
)
SELECT selected.id, selected.name, selected.nkey, COALESCE(selected.system_key,''),
       selected.is_system, selected.sort_order,
       (SELECT count(*) FROM tasks WHERE category_id=selected.id AND deleted_at IS NULL),
       selected.created_at, selected.updated_at
FROM selected, updated`, taskID, *categoryID, TaskCategorySourceManual))
	if err == sql.ErrNoRows {
		var taskExists bool
		if checkErr := d.QueryRow(`SELECT EXISTS(SELECT 1 FROM tasks WHERE id=$1 AND deleted_at IS NULL)`, taskID).Scan(&taskExists); checkErr != nil {
			return nil, checkErr
		}
		if !taskExists {
			return nil, ErrTaskCategoryTaskNotFound
		}
		return nil, ErrTaskCategoryNotFound
	}
	if err != nil {
		return nil, err
	}
	return &category, nil
}

// SetTasksCategory moves several tasks into one category (nil = uncategorized)
// inside a single transaction, so a half-applied batch is never observable.
// It returns the ids that were actually updated — ids missing from that slice
// were deleted between selection and submit — plus the refreshed category row
// whose task_count already reflects this move.
func (d *DB) SetTasksCategory(taskIDs []int64, categoryID *int64) ([]int64, *TaskCategory, error) {
	if len(taskIDs) == 0 {
		return nil, nil, fmt.Errorf("%w: task ids are required", ErrTaskCategoryInvalid)
	}
	if len(taskIDs) > MaxTaskCategoryBatchSize {
		return nil, nil, fmt.Errorf("%w: at most %d tasks per request", ErrTaskCategoryInvalid, MaxTaskCategoryBatchSize)
	}
	for _, id := range taskIDs {
		if id <= 0 {
			return nil, nil, fmt.Errorf("%w: task id must be positive", ErrTaskCategoryInvalid)
		}
	}
	if categoryID != nil && *categoryID <= 0 {
		return nil, nil, fmt.Errorf("%w: category id must be positive", ErrTaskCategoryInvalid)
	}
	tx, err := d.Begin()
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback() //nolint:errcheck

	// Checking the category inside the transaction keeps a concurrent delete from
	// turning the UPDATE below into a foreign key violation.
	if categoryID != nil {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM task_categories WHERE id=$1)`, *categoryID).Scan(&exists); err != nil {
			return nil, nil, err
		}
		if !exists {
			return nil, nil, ErrTaskCategoryNotFound
		}
	}
	source := TaskCategorySourceUncategorized
	if categoryID != nil {
		source = TaskCategorySourceManual
	}
	rows, err := tx.Query(`
UPDATE tasks SET category_id=$2, category_source=$3, category_confidence=NULL,
       category_reason='', category_classifier_version='', category_classified_at=now()
WHERE id=ANY($1::bigint[]) AND deleted_at IS NULL
RETURNING id`, taskIDs, categoryID, source)
	if err != nil {
		return nil, nil, err
	}
	updated := make([]int64, 0, len(taskIDs))
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		updated = append(updated, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	var category *TaskCategory
	if categoryID != nil {
		fetched, err := scanTaskCategory(tx.QueryRow(`
SELECT `+taskCategoryCols+`
FROM task_categories category
LEFT JOIN tasks task ON task.category_id=category.id
WHERE category.id=$1
GROUP BY category.id`, *categoryID))
		if err != nil {
			return nil, nil, err
		}
		category = &fetched
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return updated, category, nil
}

// seedDefaultTaskCategories creates or adopts the built-in categories without
// overwriting user-renamed display names. system_key stays stable across renames.
func (d *DB) seedDefaultTaskCategories() error {
	for _, definition := range DefaultTaskCategories {
		name, nkey, err := normalizeTaskCategoryName(definition.Name)
		if err != nil {
			return err
		}
		var id int64
		err = d.QueryRow(`SELECT id FROM task_categories WHERE system_key=$1`, definition.SystemKey).Scan(&id)
		if err == nil {
			if _, err := d.Exec(`UPDATE task_categories SET is_system=true, sort_order=$2 WHERE id=$1`, id, definition.SortOrder); err != nil {
				return err
			}
			continue
		}
		if err != sql.ErrNoRows {
			return err
		}
		err = d.QueryRow(`SELECT id FROM task_categories WHERE nkey=$1 AND system_key IS NULL`, nkey).Scan(&id)
		if err == nil {
			if _, err := d.Exec(`UPDATE task_categories SET system_key=$2, is_system=true, sort_order=$3 WHERE id=$1`, id, definition.SystemKey, definition.SortOrder); err != nil {
				return err
			}
			continue
		}
		if err != sql.ErrNoRows {
			return err
		}
		if _, err := d.Exec(`
INSERT INTO task_categories(name, nkey, system_key, is_system, sort_order)
VALUES ($1,$2,$3,true,$4)`, name, nkey, definition.SystemKey, definition.SortOrder); err != nil {
			return err
		}
	}
	return nil
}

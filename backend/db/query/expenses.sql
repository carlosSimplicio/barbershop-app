-- name: ListExpenseDefaultCategories :many
SELECT code, name
FROM expense_default_categories
ORDER BY position;

-- name: ListExpenseCategories :many
SELECT id, name, active
FROM expense_categories
WHERE establishment_id = sqlc.arg(establishment_id)
-- A fixed collation keeps accented names in order whatever the database locale is.
ORDER BY name_key COLLATE "pt-BR-x-icu", id;

-- name: CreateExpenseCategory :one
INSERT INTO expense_categories (establishment_id, name, name_key)
VALUES (sqlc.arg(establishment_id), sqlc.arg(name), sqlc.arg(name_key))
RETURNING id, name, active;

-- name: UpdateExpenseCategory :one
UPDATE expense_categories SET
    name = COALESCE(sqlc.narg(name)::text, name),
    name_key = COALESCE(sqlc.narg(name_key)::text, name_key),
    active = COALESCE(sqlc.narg(active)::boolean, active),
    updated_at = CASE
        WHEN name IS DISTINCT FROM COALESCE(sqlc.narg(name)::text, name)
            OR active IS DISTINCT FROM COALESCE(sqlc.narg(active)::boolean, active)
        THEN statement_timestamp() ELSE updated_at END
WHERE id = sqlc.arg(id) AND establishment_id = sqlc.arg(establishment_id)
RETURNING id, name, active;

-- name: GetExpenseDefaultCategory :one
SELECT code
FROM expense_default_categories
WHERE code = sqlc.arg(code);

-- name: LockActiveExpenseCategory :one
SELECT id
FROM expense_categories
WHERE establishment_id = sqlc.arg(establishment_id) AND id = sqlc.arg(id) AND active
FOR SHARE;

-- name: GetExpenseCreation :one
SELECT expense_id, request_digest
FROM expense_creation_operations
WHERE establishment_id = sqlc.arg(establishment_id) AND operation_key = sqlc.arg(operation_key);

-- name: RecordExpenseCreation :exec
INSERT INTO expense_creation_operations (establishment_id, operation_key, expense_id, request_digest)
VALUES (sqlc.arg(establishment_id), sqlc.arg(operation_key), sqlc.arg(expense_id), sqlc.arg(request_digest));

-- name: InsertExpense :one
INSERT INTO expenses (
    establishment_id, description, default_category_code, category_id, amount_cents,
    planned_date, paid_date, status, created_by, created_at
)
VALUES (
    sqlc.arg(establishment_id), sqlc.arg(description), sqlc.narg(default_category_code), sqlc.narg(category_id), sqlc.arg(amount_cents),
    sqlc.arg(planned_date), sqlc.narg(paid_date), sqlc.arg(status), sqlc.arg(created_by), sqlc.arg(created_at)
)
RETURNING id;

-- name: RecordExpenseChange :execrows
-- The new values come from the expense itself, so the history always matches what was stored.
INSERT INTO expense_changes (
    establishment_id, expense_id, kind, changed_by, changed_at, reason, previous_version, new_version,
    previous_description, previous_default_category_code, previous_category_id, previous_amount_cents,
    previous_planned_date, previous_paid_date, previous_status,
    new_description, new_default_category_code, new_category_id, new_amount_cents,
    new_planned_date, new_paid_date, new_status, edit_request_digest
)
SELECT expense.establishment_id, expense.id, sqlc.arg(kind), sqlc.arg(changed_by), sqlc.arg(changed_at), sqlc.narg(reason),
       sqlc.narg(previous_version), expense.version,
       sqlc.narg(previous_description), sqlc.narg(previous_default_category_code), sqlc.narg(previous_category_id), sqlc.narg(previous_amount_cents),
       sqlc.narg(previous_planned_date), sqlc.narg(previous_paid_date), sqlc.narg(previous_status),
       expense.description, expense.default_category_code, expense.category_id, expense.amount_cents,
       expense.planned_date, expense.paid_date, expense.status, sqlc.narg(edit_request_digest)
FROM expenses AS expense
WHERE expense.establishment_id = sqlc.arg(establishment_id) AND expense.id = sqlc.arg(expense_id);

-- name: GetExpense :one
SELECT expense.id, expense.version, expense.description, expense.default_category_code, expense.category_id,
       COALESCE(default_category.name, custom_category.name, '')::text AS category_name,
       COALESCE(custom_category.active, true)::boolean AS category_active,
       expense.amount_cents, expense.planned_date, expense.paid_date, expense.status,
       expense.canceled_at, expense.cancellation_reason
FROM expenses AS expense
LEFT JOIN expense_default_categories AS default_category ON default_category.code = expense.default_category_code
LEFT JOIN expense_categories AS custom_category
  ON (custom_category.id, custom_category.establishment_id) = (expense.category_id, expense.establishment_id)
WHERE expense.establishment_id = sqlc.arg(establishment_id) AND expense.id = sqlc.arg(id);

-- Each list names its status, so a generic plan can use the partial index of that status.

-- name: ListPlannedExpenses :many
SELECT expense.id, expense.version, expense.description, expense.default_category_code, expense.category_id,
       COALESCE(default_category.name, custom_category.name, '')::text AS category_name,
       COALESCE(custom_category.active, true)::boolean AS category_active,
       expense.amount_cents, expense.planned_date, expense.paid_date, expense.status,
       expense.canceled_at, expense.cancellation_reason
FROM expenses AS expense
LEFT JOIN expense_default_categories AS default_category ON default_category.code = expense.default_category_code
LEFT JOIN expense_categories AS custom_category
  ON (custom_category.id, custom_category.establishment_id) = (expense.category_id, expense.establishment_id)
WHERE expense.establishment_id = sqlc.arg(establishment_id) AND expense.status = 'planned'
ORDER BY expense.planned_date, expense.id
LIMIT (sqlc.arg(page_limit)::integer + 1) OFFSET sqlc.arg(page_offset)::integer;

-- name: ListPaidExpenses :many
SELECT expense.id, expense.version, expense.description, expense.default_category_code, expense.category_id,
       COALESCE(default_category.name, custom_category.name, '')::text AS category_name,
       COALESCE(custom_category.active, true)::boolean AS category_active,
       expense.amount_cents, expense.planned_date, expense.paid_date, expense.status,
       expense.canceled_at, expense.cancellation_reason
FROM expenses AS expense
LEFT JOIN expense_default_categories AS default_category ON default_category.code = expense.default_category_code
LEFT JOIN expense_categories AS custom_category
  ON (custom_category.id, custom_category.establishment_id) = (expense.category_id, expense.establishment_id)
WHERE expense.establishment_id = sqlc.arg(establishment_id) AND expense.status = 'paid'
  AND expense.paid_date BETWEEN sqlc.arg(start_date)::date AND sqlc.arg(end_date)::date
ORDER BY expense.paid_date DESC, expense.id DESC
LIMIT (sqlc.arg(page_limit)::integer + 1) OFFSET sqlc.arg(page_offset)::integer;

-- name: ListCanceledExpenses :many
SELECT expense.id, expense.version, expense.description, expense.default_category_code, expense.category_id,
       COALESCE(default_category.name, custom_category.name, '')::text AS category_name,
       COALESCE(custom_category.active, true)::boolean AS category_active,
       expense.amount_cents, expense.planned_date, expense.paid_date, expense.status,
       expense.canceled_at, expense.cancellation_reason
FROM expenses AS expense
LEFT JOIN expense_default_categories AS default_category ON default_category.code = expense.default_category_code
LEFT JOIN expense_categories AS custom_category
  ON (custom_category.id, custom_category.establishment_id) = (expense.category_id, expense.establishment_id)
WHERE expense.establishment_id = sqlc.arg(establishment_id) AND expense.status = 'canceled'
ORDER BY expense.canceled_at DESC, expense.id DESC
LIMIT (sqlc.arg(page_limit)::integer + 1) OFFSET sqlc.arg(page_offset)::integer;

-- name: UpdateExpense :execrows
UPDATE expenses
SET description = sqlc.arg(description), default_category_code = sqlc.narg(default_category_code), category_id = sqlc.narg(category_id),
    amount_cents = sqlc.arg(amount_cents), planned_date = sqlc.arg(planned_date), paid_date = sqlc.narg(paid_date), status = sqlc.arg(status),
    canceled_at = sqlc.narg(canceled_at), canceled_by = sqlc.narg(canceled_by), cancellation_reason = sqlc.narg(cancellation_reason),
    version = version + 1
WHERE establishment_id = sqlc.arg(establishment_id) AND id = sqlc.arg(id) AND version = sqlc.arg(previous_version);

-- name: GetExpenseChange :one
SELECT kind, changed_by, reason, previous_version, edit_request_digest
FROM expense_changes
WHERE establishment_id = sqlc.arg(establishment_id) AND expense_id = sqlc.arg(expense_id) AND new_version = sqlc.arg(new_version);

-- name: ListExpenseHistory :many
-- Categories show their current name. Versions stay ordered even if the clock moves backward.
SELECT change.id, change.kind, change.changed_at, COALESCE(change.reason, '')::text AS reason, actor.role AS actor_role,
       (change.previous_version IS NOT NULL)::boolean AS has_previous,
       COALESCE(change.previous_description, '')::text AS previous_description, change.previous_default_category_code, change.previous_category_id,
       COALESCE(previous_default.name, previous_custom.name, '')::text AS previous_category_name,
       COALESCE(previous_custom.active, true)::boolean AS previous_category_active,
       COALESCE(change.previous_amount_cents, 0)::integer AS previous_amount_cents, change.previous_planned_date, change.previous_paid_date,
       COALESCE(change.previous_status, '')::text AS previous_status,
       change.new_description, change.new_default_category_code, change.new_category_id,
       COALESCE(new_default.name, new_custom.name, '')::text AS new_category_name,
       COALESCE(new_custom.active, true)::boolean AS new_category_active,
       change.new_amount_cents, change.new_planned_date, change.new_paid_date, change.new_status
FROM expense_changes AS change
JOIN users AS actor ON (actor.id, actor.establishment_id) = (change.changed_by, change.establishment_id)
LEFT JOIN expense_default_categories AS previous_default ON previous_default.code = change.previous_default_category_code
LEFT JOIN expense_categories AS previous_custom
  ON (previous_custom.id, previous_custom.establishment_id) = (change.previous_category_id, change.establishment_id)
LEFT JOIN expense_default_categories AS new_default ON new_default.code = change.new_default_category_code
LEFT JOIN expense_categories AS new_custom
  ON (new_custom.id, new_custom.establishment_id) = (change.new_category_id, change.establishment_id)
WHERE change.establishment_id = sqlc.arg(establishment_id) AND change.expense_id = sqlc.arg(expense_id)
ORDER BY change.new_version DESC
LIMIT (sqlc.arg(page_limit)::integer + 1) OFFSET sqlc.arg(page_offset)::integer;

-- name: SumPaidExpenses :one
SELECT COALESCE(sum(amount_cents), 0)::bigint AS total_cents
FROM expenses
WHERE establishment_id = sqlc.arg(establishment_id) AND status = 'paid'
  AND paid_date BETWEEN sqlc.arg(start_date)::date AND sqlc.arg(end_date)::date;

ALTER TABLE nodes DROP COLUMN sandbox_models;
ALTER TABLE sandboxes DROP COLUMN model_id;
DROP TABLE sandbox_model_usage;
DROP TABLE sandbox_model_calls;
DROP TABLE sandbox_model_budgets;
DROP TABLE sandbox_models;

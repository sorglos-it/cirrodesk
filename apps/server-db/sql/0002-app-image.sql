-- P5: the reference of the container image an app was built from, so the
-- controller can remove it again (dbapi.App.Image). Nullable as every column
-- added later; rows from before read as "". ADD without the word COLUMN,
-- which MSSQL and Oracle do not know.
ALTER TABLE cd_app ADD image {{key}};

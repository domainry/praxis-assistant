\set ON_ERROR_STOP on

BEGIN;

-- A PostgreSQL ERROR can include the whole rejected row or echo an invalid
-- value in its primary message. Keep routine failures in Runtime's bounded
-- diagnostics and suppress payload-bearing server messages for this login.
SELECT format(
    'ALTER ROLE %I IN DATABASE %I SET %I = %L',
    :'recorder_role', current_database(), parameter, value
)
FROM (VALUES
    ('log_min_messages', 'fatal'),
    ('log_error_verbosity', 'terse'),
    ('log_min_error_statement', 'panic'),
    ('log_statement', 'none'),
    ('log_duration', 'off'),
    ('log_min_duration_statement', '-1'),
    ('log_min_duration_sample', '-1'),
    ('log_transaction_sample_rate', '0'),
    ('log_parameter_max_length', '0'),
    ('log_parameter_max_length_on_error', '0')
) AS policy(parameter, value)
\gexec

COMMIT;

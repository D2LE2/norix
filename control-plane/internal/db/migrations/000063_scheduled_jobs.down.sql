UPDATE notification_channels SET events = events - 'job.failed';
DROP TABLE job_runs;
DROP TABLE scheduled_jobs;

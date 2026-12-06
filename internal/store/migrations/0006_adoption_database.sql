CREATE UNIQUE INDEX uk_adoption_ok_database
    ON adoption(opportunity_id, reef_database_id)
    WHERE status = 'ok';

DROP INDEX uk_adoption_ok;

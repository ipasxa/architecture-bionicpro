CREATE TABLE IF NOT EXISTS telemetry_data (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    prosthesis_id UUID NOT NULL,
    "timestamp" TIMESTAMP NOT NULL,
    sensor_data JSONB,
    actuator_commands JSONB,
    battery_level FLOAT,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_telemetry_prosthesis_id ON telemetry_data(prosthesis_id);
CREATE INDEX IF NOT EXISTS idx_telemetry_timestamp ON telemetry_data("timestamp");
CREATE INDEX IF NOT EXISTS idx_telemetry_prosthesis_timestamp ON telemetry_data(prosthesis_id, "timestamp");

-- INSERT INTO telemetry_data (prosthesis_id, "timestamp", sensor_data, actuator_commands, battery_level) VALUES ('156a0c52-c1bd-4a98-89f4-a0886255ec5f', CURRENT_TIMESTAMP, jsonb_build_object('sensor', (random() * 100)::INTEGER), jsonb_build_object('cmd', (random() * 100)::INTEGER), (random() * 100)::FLOAT);

-- DO $$
-- DECLARE
--     prosthesis_ids UUID[] := ARRAY[
--         '660e8400-e29b-41d4-a716-446655440000',
--         '660e8400-e29b-41d4-a716-446655440001',
--         '660e8400-e29b-41d4-a716-446655440002'
--     ];
--     prosthesis_id UUID;
--     i INTEGER;
--     ts TIMESTAMPTZ;  -- переименовали переменную и сделали timestamptz
-- BEGIN
--     FOR i IN 1..array_length(prosthesis_ids, 1) LOOP
--         prosthesis_id := prosthesis_ids[i];

--         FOR ts IN
--             SELECT generate_series(
--                 CURRENT_TIMESTAMP - INTERVAL '7 days',  -- эти выражения имеют тип timestamptz
--                 CURRENT_TIMESTAMP,
--                 INTERVAL '1 hour'
--             )
--         LOOP
--             IF random() < 0.3 THEN
--                 INSERT INTO telemetry_data (
--                     prosthesis_id,
--                     "timestamp",
--                     sensor_data,
--                     actuator_commands,
--                     battery_level
--                 ) VALUES (
--                     prosthesis_id,
--                     ts,
--                     jsonb_build_object(
--                         'sensor1', (random() * 100)::INTEGER,
--                         'sensor2', (random() * 100)::INTEGER,
--                         'sensor3', (random() * 100)::INTEGER
--                     ),
--                     jsonb_build_object(
--                         'command', CASE WHEN random() < 0.5 THEN 'grasp' ELSE 'release' END,
--                         'intensity', (random() * 100)::INTEGER
--                     ),
--                     (random() * 100)::FLOAT
--                 );
--             END IF;
--         END LOOP;
--     END LOOP;
-- END $$;

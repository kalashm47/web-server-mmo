-- Create world state table
CREATE TABLE IF NOT EXISTS world_state (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    zone_id VARCHAR(50),
    player_id UUID REFERENCES players(id),
    position_x FLOAT,
    position_y FLOAT,
    last_update TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- +goose Up
CREATE TABLE orders (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    total_price BIGINT NOT NULL CHECK (total_price > 0),
    status TEXT NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    created_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE order_items (
    order_id BIGINT NOT NULL REFERENCES orders(id),
    position INTEGER NOT NULL CHECK (position > 0),
    name TEXT NOT NULL CHECK (btrim(name) <> ''),
    quantity BIGINT NOT NULL CHECK (quantity > 0),
    price BIGINT NOT NULL CHECK (price > 0),
    PRIMARY KEY (order_id, position)
);

CREATE TABLE order_status_history (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id BIGINT NOT NULL REFERENCES orders(id),
    status TEXT NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    changed_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX history_order_id_idx ON order_status_history (order_id, id);

-- +goose Down
DROP TABLE order_status_history;
DROP TABLE order_items;
DROP TABLE orders;

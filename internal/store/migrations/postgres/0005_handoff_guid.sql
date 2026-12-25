-- guid is the managed system GUID of the iDRAC. It is NULL for a handoff stored
-- without one. gpsu then can't tell when another iDRAC takes over the address.
ALTER TABLE handoffs ADD COLUMN guid BYTEA;

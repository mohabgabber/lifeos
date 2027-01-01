package platform

// The receipt commits with its mutation. At most one anonymous timestamp
// per transaction, even for imports. Service jobs do not count as devices.
func (a AppRequest) WriteReceipt() error {
	if a.Session == "" {
		return nil
	}
	_, err := a.Tx.ExecContext(a.Ctx, `INSERT INTO lifeos_sync_event(session_key)
 SELECT digest FROM sessions WHERE digest=$1 AND member=$2 AND expires>now()
 ON CONFLICT DO NOTHING`, a.Session, a.ID)
	return err
}

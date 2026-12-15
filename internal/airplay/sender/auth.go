// Ported from saundo (github.com/4202217/saundo, GPL-3.0-only), commit 9be3595.

package sender

// PasswordRejected reports whether the receiver refused the saved password
// during this session's handshake.
func (s *Sender) PasswordRejected() bool { return s.passwordRejected }

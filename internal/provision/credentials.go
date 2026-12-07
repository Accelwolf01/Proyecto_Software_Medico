package provision

import (
	"crypto/rand"
	"fmt"
	"math/big"
)

// passwordAlphabet omite los caracteres que se confunden al dictar o copiar a
// mano (l, I, O, 0, 1). La contraseña se muestra una sola vez: tiene que poder
// transcribirse sin dudas.
const passwordAlphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// passwordLength es cómodo para escribir una vez y suficiente para una cuenta
// genérica. El administrador puede restablecerla después.
const passwordLength = 16

// GeneratePassword devuelve una contraseña aleatoria criptográficamente segura.
func GeneratePassword() (string, error) {
	limit := big.NewInt(int64(len(passwordAlphabet)))
	out := make([]byte, passwordLength)
	for i := range out {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", fmt.Errorf("generar la contraseña de la cuenta: %w", err)
		}
		out[i] = passwordAlphabet[n.Int64()]
	}
	return string(out), nil
}

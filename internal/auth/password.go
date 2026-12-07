package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Parámetros de argon2id. Los valores siguen la recomendación de la RFC 9106
// para un servicio interactivo: memoria de 64 MiB, una pasada y cuatro hilos.
const (
	argonMemoryKiB   = 64 * 1024
	argonIterations  = 1
	argonParallelism = 4
	argonKeyLength   = 32
	argonSaltLength  = 16
)

// ErrInvalidHash indica que la cadena almacenada no es un hash argon2id válido.
var ErrInvalidHash = errors.New("el hash de contraseña no tiene un formato válido")

// HashPassword deriva un hash argon2id con sal aleatoria y lo devuelve en el
// formato de cadena de contraseña (PHC): $argon2id$v=..$m=..,t=..,p=..$sal$hash.
// La contraseña nunca se almacena ni se registra en claro.
func HashPassword(password PersonCredential) (string, error) {
	salt := make([]byte, argonSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generar la sal de la contraseña: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonIterations, argonMemoryKiB, argonParallelism, argonKeyLength)

	encoding := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemoryKiB, argonIterations, argonParallelism,
		encoding.EncodeToString(salt), encoding.EncodeToString(key)), nil
}

// VerifyPassword comprueba si la contraseña corresponde al hash almacenado. La
// comparación es de tiempo constante para no filtrar información por el tiempo
// de respuesta.
func VerifyPassword(password PersonCredential, encoded string) (bool, error) {
	params, salt, key, err := decodeHash(encoded)
	if err != nil {
		return false, err
	}
	computed := argon2.IDKey([]byte(password), salt, params.iterations, params.memory, params.parallelism, uint32(len(key)))
	return subtle.ConstantTimeCompare(key, computed) == 1, nil
}

type argonParams struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
}

// decodeHash interpreta el formato PHC de argon2id.
func decodeHash(encoded string) (argonParams, []byte, []byte, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return argonParams{}, nil, nil, ErrInvalidHash
	}

	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return argonParams{}, nil, nil, ErrInvalidHash
	}

	var params argonParams
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.memory, &params.iterations, &params.parallelism); err != nil {
		return argonParams{}, nil, nil, ErrInvalidHash
	}

	encoding := base64.RawStdEncoding
	salt, err := encoding.DecodeString(parts[4])
	if err != nil {
		return argonParams{}, nil, nil, ErrInvalidHash
	}
	key, err := encoding.DecodeString(parts[5])
	if err != nil {
		return argonParams{}, nil, nil, ErrInvalidHash
	}
	return params, salt, key, nil
}

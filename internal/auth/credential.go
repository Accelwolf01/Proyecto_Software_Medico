package auth

// PersonCredential es un secreto que una persona conoce y escribe: una
// contraseña o un PIN. Es un tipo propio a propósito.
//
// Go no convierte entre tipos con nombre sin una conversión explícita, así que
// el compilador impide pasar por accidente una clave de servidor donde se espera
// una credencial de persona, y al revés. La separación no es ceremonia: son dos
// caminos distintos. La credencial de persona identifica a alguien con derechos
// y deja rastro en la auditoría; la clave de máquina solo abre operaciones de
// servidor y nunca debe producir una sesión.
type PersonCredential string

// MachineKey es una clave de servidor para operaciones automáticas. Nunca se
// acepta en un camino de identidad: no autentica a una persona ni abre sesión.
type MachineKey string

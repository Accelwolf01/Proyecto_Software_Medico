//go:build !windows

package main

import "errors"

// isWindowsService es falso fuera de Windows: el arranque como servicio del
// administrador de servicios solo existe allí. El binario para Linux corre como
// proceso normal, a cargo del sistema de inicio que elija el consultorio.
func isWindowsService() bool { return false }

// runAsWindowsService no tiene sentido fuera de Windows y se informa como error
// en lugar de arrancar un servidor a medias.
func runAsWindowsService() error {
	return errors.New("el modo servicio de Windows no está disponible en este sistema")
}

# Procedimiento de Respaldo y Restauración para Consultorios

**Versión 1.0** — Para dueños y personal administrativo (no requiere conocimientos técnicos)

---

## ⚠️ ANTES DE EMPEZAR: LO QUE DEBES SABER

### Los respaldos NO están cifrados
El archivo de respaldo contiene **todas las historias clínicas, datos de pacientes, recetas, certificados y adjuntos (fotos, radiografías) en claro**. Cualquiera que tenga el archivo puede leerlo.

> **La protección es la custodia física**, no la criptografía.

### Dónde guardar el respaldo (ORDEN DE PRIORIDAD)
1. **Disco USB externo** que guardás bajo llave en el consultorio (MEJOR)
2. **Disco duro externo** que te llevás a tu casa cada noche
3. **Carpeta en red local** de otra máquina del consultorio (solo si esa máquina también está bajo llave)
4. ❌ **NO uses** OneDrive, Google Drive, Dropbox, iCloud ni ninguna nube sincronizada: sube las historias en claro a internet

### Cuándo hacer respaldo
- **Diario** al cerrar el consultorio (recomendado)
- **Antes de cualquier actualización** del sistema
- **Antes de cambios importantes** (nuevos usuarios, cambio de configuración)

---

## 1. CÓMO HACER UN RESPALDO (desde la aplicación)

### Opción A: Desde la pantalla "Respaldo y datos" (recomendada)
1. Iniciá sesión como **administrador** o usuario con permiso "Generar respaldo"
2. Andá a **Administración → Respaldo y datos**
3. Hacé clic en **"Crear respaldo ahora"**
4. Esperá a que termine (verás una barra de progreso)
5. Cuando aparezca **"Respaldo creado"**, anotá:
   - El **ID** (ej: `20261021_143022_a1b2`)
   - El **tamaño** (ej: `245 MB`)
   - La **fecha y hora**

### Opción B: Respaldo programado (automático)
El sistema puede configurarse para hacer respaldo automático cada noche.
- Preguntale a tu proveedor técnico que lo active.
- **Igual tenés que verificar** que el archivo se copió al disco externo.

---

## 2. CÓMO COPIAR EL RESPALDO AL DISCO EXTERNO (PASO CRÍTICO)

> **Si no copiás el archivo a un disco físico aparte, el respaldo no sirve de nada** si se rompe el disco del servidor, hay un incendio, robo o ransomware.

### Pasos:
1. Conectá tu **disco USB externo** a la máquina del servidor
2. Abrí el explorador de archivos (Windows: `Win + E`)
3. Andá a la carpeta de respaldos del sistema:
   ```
   C:\Consultorios\backups\
   ```
   *(o la carpeta que te indicó tu técnico al instalar)*
4. Buscá el archivo **más reciente** (nombre: `backup_20261021_143022_a1b2.zip`)
5. **Copialo** (Ctrl+C) y **pegalo** (Ctrl+V) en tu disco USB externo
6. Verificá que el archivo en el USB tenga **el mismo tamaño** que el original
7. **Desconectá el USB** y guardalo bajo llave

### Lista de verificación semanal (imprimí y poné en la pared)
```
☐ Lunes:    Respaldo copiado a USB _______  Firmado: _______
☐ Martes:   Respaldo copiado a USB _______  Firmado: _______
☐ Miércoles: Respaldo copiado a USB _______  Firmado: _______
☐ Jueves:   Respaldo copiado a USB _______  Firmado: _______
☐ Viernes:  Respaldo copiado a USB _______  Firmado: _______
☐ Sábado:   Respaldo copiado a USB _______  Firmado: _______
☐ Domingo:  Respaldo copiado a USB _______  Firmado: _______
```

---

## 3. QUÉ HACER SI EL SERVIDOR FALLA (PROMOCIÓN CLIENTE → SERVIDOR)

> **Escenario:** La máquina servidor no enciende, se rompió el disco, fue robada, o hay ransomware.
> **Solución:** Cualquier máquina cliente con un respaldo reciente puede **convertirse en el nuevo servidor**.

### Lo que necesitás:
- Una máquina Windows (puede ser una notebook, otra PC del consultorio, o una nueva)
- El **archivo de respaldo .zip** más reciente (en tu disco USB)
- El **mismo programa** `consultorios.exe` (copialo del servidor original o bajalo de nuevo)

### PASO A PASO (léelo todo antes de empezar):

#### 1. Prepará la máquina nueva
- Conectala a la **misma red local** (cable de red o WiFi del consultorio)
- Asegurate de que tenga **Windows 10/11** y sea **de 64 bits**
- Desactivá temporalmente el antivirus (Windows Defender) para la instalación

#### 2. Copiá el programa y el respaldo
- Creá una carpeta: `C:\Consultorios\`
- Copiá ahí:
  - `consultorios.exe` (el programa)
  - `backup_20261021_143022_a1b2.zip` (tu respaldo más reciente)

#### 3. Ejecutá la promoción (UNA SOLA VEZ)
Abrí **PowerShell o Símbolo del sistema como Administrador**:
- Click derecho en el botón Inicio → "Terminal (Admin)" o "PowerShell (Admin)"

Ejecutá este comando (cambiá las rutas si usaste otras carpetas):

```powershell
cd C:\Consultorios
.\consultorios.exe promote -backup backup_20261021_143022_a1b2.zip -data C:\Consultorios\data -addr 0.0.0.0:8080
```

**Te va a pedir confirmación:**
```
⚠️  PROMOCIÓN CLIENTE → SERVIDOR
================================
Directorio de datos: C:\Consultorios\data
Archivo de respaldo: C:\Consultorios\backup_20261021_143022_a1b2.zip
Servidor escuchará en: 0.0.0.0:8080

ADVERTENCIA: Esto REEMPLAZARÁ la base de datos actual si existe.
El servidor original DEBE estar detenido (apagado).

Escribí "PROMOVER" para confirmar:
```

Escribí exactamente: **PROMOVER** y presioná Enter.

#### 4. Esperá a que termine
Verás algo como:
```
[1/3] Verificando integridad del respaldo...
    ✓ Integridad verificada
[2/3] Restaurando base de datos, adjuntos y documentos...
    ✓ Restauración completada
[3/3] Ejecutando migraciones...
    ✓ Migraciones aplicadas

✓ Promoción completada. Iniciando servidor...
   Presioná Ctrl+C para detener.
```

#### 5. ¡Listo! El servidor está corriendo
- En esa misma ventana verás: `escuchando en https://0.0.0.0:8080`
- **NO cierres esa ventana** mientras el consultorio funcione
- Los otros equipos (clientes) se conectarán automáticamente por mDNS
- Si no se conectan, en cada cliente poné la IP de esta máquina (ej: `https://192.168.1.50:8080`)

#### 6. Para que arranque solo al encender la PC (opcional)
Preguntale a tu técnico que configure el **arranque automático** (Tarea del Programador de Windows).

---

## 4. PRUEBA PERIÓDICA DE RESTAURACIÓN (OBLIGATORIA)

> **Un respaldo que nunca se probó no se sabe si sirve. Descubrirlo el día de la emergencia es demasiado tarde.**

### Frecuencia: **Una vez por mes** (poné recordatorio en el calendario)

### Procedimiento de prueba (en máquina aparte o en modo prueba):

#### Opción A: En una máquina de prueba (recomendada, más segura)
1. Usá una notebook o PC que **NO sea** el servidor de producción
2. Copiá `consultorios.exe` y el **último respaldo .zip** a `C:\TestConsultorios\`
3. Abrí PowerShell como Admin y ejecutá:
   ```powershell
   cd C:\TestConsultorios
   .\consultorios.exe restore -backup backup_20261021_143022_a1b2.zip -data C:\TestConsultorios\data
   ```
4. Escribí `RESTAURAR` cuando pida confirmación
5. Cuando termine, ejecutá el servidor de prueba:
   ```powershell
   .\consultorios.exe -data C:\TestConsultorios\data -addr 127.0.0.1:18080
   ```
6. Abrí el navegador en `https://127.0.0.1:18080`
7. Iniciá sesión con tu usuario/admin
8. Verificá:
   - ☐ ¿Aparecen los pacientes recientes?
   - ☐ ¿Se abre una historia clínica?
   - ☐ ¿Se ve un adjunto (foto/radiografía)?
   - ☐ ¿Funciona la agenda?
9. Cerrá el servidor (Ctrl+C en la ventana)
10. Borrá la carpeta `C:\TestConsultorios\`

#### Opción B: Desde la aplicación (solo verificación de integridad)
1. En el servidor real, andá a **Administración → Respaldo y datos**
2. Hacé clic en **"Verificar último respaldo"**
3. Debe decir: **"Integridad verificada ✓"**

### Registro de pruebas (imprimí y archivá)
```
Fecha        | Respaldo probado (ID)     | ¿Funcionó? | Quién probó | Observaciones
-------------|---------------------------|------------|-------------|--------------
2026-10-01   | 20260930_235959_xxxx      | ✓ Sí       | Dr. Pérez   | Todo OK
2026-11-01   | 20261031_235959_xxxx      | ✓ Sí       | Sec. Gómez  | Todo OK
2026-12-01   | 20261130_235959_xxxx      | ✗ No       | Dr. Pérez   | Error en adjuntos - ver ticket #123
```

---

## 5. QUÉ HACER SI ALGO SALE MAL

| Problema | Qué hacer |
|----------|-----------|
| "Integridad verificada falló" | **No uses ese respaldo**. Usá el anterior. Contactá a soporte. |
| "Base de datos bloqueada" al promover | El servidor original sigue prendido. Apagalo **completamente** (desenchufalo si hace falta). |
| "Archivo de respaldo no encontrado" | Verificá la ruta y el nombre exacto del .zip. Usá la tecla Tab para autocompletar. |
| Los clientes no se conectan al nuevo servidor | Verificá que estén en la misma red. Probá poner la IP manual en cada cliente. |
| "Puerto 8080 en uso" | Cambiá `-addr 0.0.0.0:8081` en el comando promote. |

---

## 6. CONTACTO DE EMERGENCIA

Si nada funciona:

1. **No intentes arreglar la base de datos vos mismo** (podés perder datos para siempre)
2. Contactá a tu proveedor técnico / desarrollador
3. Tené a mano:
   - El archivo `.zip` del respaldo más reciente
   - El archivo `.zip` del respaldo anterior (por si el último falla)
   - Una descripción de qué pasó (cuándo falló, qué error apareció)

---

## RESUMEN RÁPIDO (PARA PEGAR EN LA PARED)

```
🔴 DIARIO (al cerrar):
   1. Admin → Respaldo y datos → "Crear respaldo ahora"
   2. Copiar el .zip a USB externo
   3. Verificar tamaño igual
   4. Guardar USB bajo llave

🟡 MENSUAL (primer lunes):
   1. Probar restaurar en máquina de prueba
   2. Verificar que abre pacientes, historia, adjuntos, agenda
   3. Anotar en registro de pruebas

🟢 SI FALLA EL SERVIDOR:
   1. Nueva PC + consultorios.exe + respaldo.zip en C:\Consultorios\
   2. PowerShell Admin: .\consultorios.exe promote -backup backup_xxx.zip -data C:\Consultorios\data
   3. Escribir "PROMOVER"
   4. Dejar ventana abierta = servidor corriendo

❌ NUNCA:
   - Subir respaldo a nube (OneDrive, Drive, Dropbox)
   - Borrar respaldos antiguos sin probar el nuevo
   - Ejecutar promote si el servidor original sigue prendido
```

---

**Recordá:** La historia clínica es del paciente, el consultorio la **custodia**. Perderla no es solo un problema técnico, es un incumplimiento legal (15 años de retención mínima). Este procedimiento existe para que **nunca la pierdas**.
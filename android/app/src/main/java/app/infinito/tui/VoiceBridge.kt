package app.infinito.tui

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaPlayer
import android.media.MediaRecorder
import android.os.Build
import android.os.FileObserver
import android.os.Handler
import android.os.Looper
import android.util.Log
import org.json.JSONObject
import java.io.File
import java.io.RandomAccessFile

/**
 * Voz local (1.16.0): micrófono y altavoz para Infinito dentro de la app.
 *
 * El binario no puede usar el micrófono ni el audio de Android por sí mismo,
 * así que escribe una petición en JSON en [file] ({"op","archivo","id"}) y
 * aquí se atiende: "grabar" (WAV de 16 kHz mono), "parar", "reproducir" y
 * "callar". La respuesta es un archivo <file>.<id>.ok o .error; al terminar
 * de sonar se crea <archivo>.fin.
 */
class VoiceBridge(private val ctx: Context, val file: File) {

    /** Pide el permiso del micrófono a la actividad visible (null = no hay). */
    var askMic: ((done: (Boolean) -> Unit) -> Unit)? = null

    private val main = Handler(Looper.getMainLooper())
    private var observer: FileObserver? = null
    @Volatile private var recorder: Thread? = null
    @Volatile private var recording = false
    private var recPath = ""
    private var player: MediaPlayer? = null

    fun start() {
        stop()
        file.parentFile?.mkdirs()
        @Suppress("DEPRECATION")
        val obs = object : FileObserver(file.parent!!, CLOSE_WRITE) {
            override fun onEvent(event: Int, path: String?) {
                if (path != file.name) return
                val req = runCatching { JSONObject(file.readText()) }.getOrNull() ?: return
                file.delete()
                handle(req.optString("op"), req.optString("archivo"), req.optString("id"))
            }
        }
        obs.startWatching()
        observer = obs
    }

    fun stop() {
        observer?.stopWatching()
        observer = null
        recording = false
        main.post { player?.release(); player = null }
    }

    private fun reply(id: String, err: String?) {
        if (id.isEmpty()) return
        runCatching {
            if (err == null) File(file.path + ".$id.ok").writeText("ok")
            else File(file.path + ".$id.error").writeText(err)
        }
    }

    private fun handle(op: String, path: String, id: String) {
        when (op) {
            "grabar" -> withMic { ok ->
                if (!ok) reply(id, "Infinito no tiene permiso para usar el micrófono (dáselo en Ajustes de Android > Apps > Infinito > Permisos)")
                else reply(id, startRecording(path))
            }
            "parar" -> { stopRecording(); reply(id, null) }
            "reproducir" -> main.post { play(path); reply(id, null) }
            "callar" -> main.post { player?.release(); player = null; reply(id, null) }
            else -> reply(id, "petición de voz desconocida: $op")
        }
    }

    private fun hasMic() = Build.VERSION.SDK_INT < 23 ||
        ctx.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED

    private fun withMic(then: (Boolean) -> Unit) {
        if (hasMic()) { then(true); return }
        val ask = askMic
        if (ask == null) { then(false); return }
        main.post { ask { granted -> Thread { then(granted && hasMic()) }.start() } }
    }

    /** Graba en un WAV PCM de 16 bits, 16 kHz y mono; null si va bien. */
    private fun startRecording(path: String): String? {
        stopRecording()
        val rate = 16000
        val min = AudioRecord.getMinBufferSize(rate, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT)
        if (min <= 0) return "este móvil no deja grabar a 16 kHz"
        val rec = try {
            AudioRecord(MediaRecorder.AudioSource.VOICE_RECOGNITION, rate, AudioFormat.CHANNEL_IN_MONO,
                AudioFormat.ENCODING_PCM_16BIT, maxOf(min, rate))
        } catch (e: Exception) {
            return "no puedo abrir el micrófono: ${e.message}"
        }
        if (rec.state != AudioRecord.STATE_INITIALIZED) { rec.release(); return "no puedo abrir el micrófono" }
        val out = try {
            File(path).parentFile?.mkdirs()
            RandomAccessFile(path, "rw").apply { setLength(0); write(ByteArray(44)) }
        } catch (e: Exception) {
            rec.release(); return "no puedo crear ${File(path).name}: ${e.message}"
        }
        recPath = path
        recording = true
        rec.startRecording()
        val t = Thread {
            val buf = ByteArray(maxOf(min, 3200))
            var total = 0L
            try {
                while (recording) {
                    val n = rec.read(buf, 0, buf.size)
                    if (n > 0) { out.write(buf, 0, n); total += n }
                    else if (n < 0) break
                }
            } catch (e: Exception) {
                Log.e("InfinitoVoz", "grabando", e)
            } finally {
                runCatching { rec.stop() }
                rec.release()
                runCatching { writeHeader(out, total, rate); out.close() }
            }
        }
        recorder = t
        t.start()
        return null
    }

    private fun stopRecording() {
        recording = false
        recorder?.join(3000)
        recorder = null
    }

    private fun writeHeader(f: RandomAccessFile, data: Long, rate: Int) {
        fun le32(v: Long) = byteArrayOf(v.toByte(), (v shr 8).toByte(), (v shr 16).toByte(), (v shr 24).toByte())
        fun le16(v: Int) = byteArrayOf(v.toByte(), (v shr 8).toByte())
        f.seek(0)
        f.write("RIFF".toByteArray()); f.write(le32(36 + data)); f.write("WAVE".toByteArray())
        f.write("fmt ".toByteArray()); f.write(le32(16)); f.write(le16(1)); f.write(le16(1))
        f.write(le32(rate.toLong())); f.write(le32(rate * 2L)); f.write(le16(2)); f.write(le16(16))
        f.write("data".toByteArray()); f.write(le32(data))
    }

    private fun play(path: String) {
        player?.release()
        player = null
        val done = File("$path.fin")
        try {
            val p = MediaPlayer()
            p.setDataSource(path)
            p.setOnCompletionListener { runCatching { done.writeText("fin") }; it.release(); if (player === it) player = null }
            p.setOnErrorListener { mp, _, _ -> runCatching { done.writeText("error") }; mp.release(); if (player === mp) player = null; true }
            p.prepare()
            p.start()
            player = p
        } catch (e: Exception) {
            Log.e("InfinitoVoz", "reproduciendo", e)
            runCatching { done.writeText("error") }
        }
    }
}

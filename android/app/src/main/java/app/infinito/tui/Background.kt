package app.infinito.tui

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import android.util.Log

/**
 * Permiso para ejecutar en segundo plano (1.10.0): Android cierra o duerme
 * las apps con «optimización de batería», y entonces se cortan el chat, las
 * tareas programadas y los procesos de la IA (servidores, compilaciones…)
 * al salir de la app o apagar la pantalla. Aquí se pide la excepción.
 */
object Background {
    private const val TAG = "Infinito"

    fun allowed(ctx: Context): Boolean {
        if (Build.VERSION.SDK_INT < 23) return true
        val pm = ctx.getSystemService(Context.POWER_SERVICE) as PowerManager
        return pm.isIgnoringBatteryOptimizations(ctx.packageName)
    }

    @SuppressLint("BatteryLife")
    fun request(ctx: Context) {
        if (Build.VERSION.SDK_INT < 23 || allowed(ctx)) return
        val direct = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS)
            .setData(Uri.parse("package:" + ctx.packageName))
        val list = Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS)
        for (i in listOf(direct, list)) {
            try {
                if (ctx !is android.app.Activity) i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                ctx.startActivity(i)
                return
            } catch (e: Exception) {
                Log.w(TAG, "no se pudo abrir el ajuste de batería", e)
            }
        }
    }
}

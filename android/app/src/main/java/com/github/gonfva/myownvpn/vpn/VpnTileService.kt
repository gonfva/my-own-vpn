package com.github.gonfva.myownvpn.vpn

import android.app.PendingIntent
import android.content.Intent
import android.net.VpnService
import android.os.Build
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService
import com.github.gonfva.myownvpn.MainActivity
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch

/**
 * Quick Settings Tile providing one-tap connect/disconnect from Android's
 * notification shade (the mobile counterpart to the desktop system tray).
 */
class VpnTileService : TileService() {

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private var collectorJob: Job? = null

    override fun onStartListening() {
        super.onStartListening()
        MyOwnVpnService.ensureInitialized(applicationContext)
        collectorJob?.cancel()
        collectorJob = scope.launch {
            MyOwnVpnService.uiState.collect { state ->
                updateTile(state)
            }
        }
    }

    override fun onStopListening() {
        collectorJob?.cancel()
        collectorJob = null
        super.onStopListening()
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }

    override fun onClick() {
        super.onClick()
        MyOwnVpnService.ensureInitialized(applicationContext)
        val current = MyOwnVpnService.uiState.value

        when {
            current.isConnected -> MyOwnVpnService.startDisconnect(this)
            current.isDisconnected -> {
                val prepareIntent = VpnService.prepare(this)
                if (prepareIntent == null) {
                    MyOwnVpnService.startConnect(this)
                } else {
                    // VPN permission hasn't been granted yet; open MainActivity to prompt.
                    val openIntent = Intent(this, MainActivity::class.java).apply {
                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                        putExtra(MainActivity.EXTRA_AUTO_CONNECT, true)
                    }
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                        val pending = PendingIntent.getActivity(
                            this,
                            0,
                            openIntent,
                            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
                        )
                        startActivityAndCollapse(pending)
                    } else {
                        @Suppress("DEPRECATION")
                        startActivityAndCollapse(openIntent)
                    }
                }
            }
        }
    }

    private fun updateTile(state: VpnUiState) {
        val tile = qsTile ?: return
        tile.state = when {
            state.isConnected -> Tile.STATE_ACTIVE
            state.isBusy -> Tile.STATE_UNAVAILABLE
            else -> Tile.STATE_INACTIVE
        }
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            tile.subtitle = when {
                state.isConnected -> "${state.region} • ${state.formattedCost}"
                state.isBusy -> state.state
                else -> "Disconnected"
            }
        }
        tile.updateTile()
    }
}

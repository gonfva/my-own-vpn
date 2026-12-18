package com.github.gonfva.myownvpn.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import com.github.gonfva.myownvpn.MainActivity
import com.github.gonfva.myownvpn.R
import com.github.gonfva.myownvpn.storage.AndroidCredentialStore
import com.wireguard.android.backend.GoBackend
import com.wireguard.android.backend.Tunnel
import com.wireguard.config.Config
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import mobile.Engine
import mobile.EventListener
import mobile.Mobile
import mobile.TunnelBackend
import org.json.JSONArray
import org.json.JSONObject
import java.io.BufferedReader
import java.io.StringReader
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Foreground service owning the shared Go [Engine] and WireGuard [GoBackend].
 *
 * Keeps provisioning, active tunnel traffic, and cloud deprovisioning alive even
 * if the user switches apps or swipes the UI away from Recents.
 */
class MyOwnVpnService : Service() {

    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var statsPollingJob: Job? = null

    override fun onCreate() {
        super.onCreate()
        ensureInitialized(applicationContext)
        createNotificationChannel()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        ensureInitialized(applicationContext)

        when (intent?.action) {
            ACTION_CONNECT -> {
                promoteToForeground("Provisioning cloud VPN...")
                startStatsPolling()
                serviceScope.launch {
                    try {
                        engine?.connect()
                    } catch (e: Exception) {
                        _uiState.update { it.copy(lastError = e.message ?: "Connect failed") }
                        stopForegroundSafely()
                    }
                }
            }

            ACTION_DISCONNECT -> {
                promoteToForeground("Disconnecting and tearing down VM...")
                serviceScope.launch {
                    try {
                        engine?.disconnect()
                    } catch (e: Exception) {
                        _uiState.update { it.copy(lastError = e.message ?: "Disconnect failed") }
                    }
                }
            }

            ACTION_CLEANUP_ORPHAN -> {
                promoteToForeground("Cleaning up orphaned cloud VM...")
                serviceScope.launch {
                    try {
                        engine?.cleanupOrphanedSession()
                        refreshStats()
                    } catch (e: Exception) {
                        _uiState.update { it.copy(lastError = e.message ?: "Cleanup failed") }
                    } finally {
                        if (engine?.state == "Disconnected") {
                            stopForegroundSafely()
                        }
                    }
                }
            }
        }

        return START_NOT_STICKY
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onDestroy() {
        statsPollingJob?.cancel()
        serviceScope.cancel()
        super.onDestroy()
    }

    private fun startStatsPolling() {
        if (statsPollingJob?.isActive == true) return
        statsPollingJob = serviceScope.launch {
            while (isActive) {
                refreshStats()
                val st = _uiState.value
                if (st.isConnected || st.isBusy) {
                    updateNotification(st)
                } else {
                    stopForegroundSafely()
                    break
                }
                delay(1000L)
            }
        }
    }

    private fun promoteToForeground(text: String) {
        val notification = buildNotification(text, showDisconnect = true)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            startForeground(
                NOTIFICATION_ID,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE
            )
        } else {
            startForeground(NOTIFICATION_ID, notification)
        }
    }

    private fun stopForegroundSafely() {
        statsPollingJob?.cancel()
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    private fun updateNotification(state: VpnUiState) {
        val text = when {
            state.isConnected ->
                "Connected (${state.region}) • ${state.formattedTime} • ${state.formattedCost}"
            else -> "${state.state}: ${state.statusMessage}"
        }
        val nm = getSystemService(NotificationManager::class.java)
        nm.notify(NOTIFICATION_ID, buildNotification(text, showDisconnect = state.isConnected))
    }

    private fun buildNotification(contentText: String, showDisconnect: Boolean): Notification {
        val openIntent = PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
        )

        val builder = NotificationCompat.Builder(this, CHANNEL_ID)
            .setSmallIcon(android.R.drawable.ic_lock_lock)
            .setContentTitle(getString(R.string.app_name))
            .setContentText(contentText)
            .setOngoing(true)
            .setContentIntent(openIntent)
            .setPriority(NotificationCompat.PRIORITY_LOW)

        if (showDisconnect) {
            val disconnectIntent = PendingIntent.getService(
                this,
                1,
                Intent(this, MyOwnVpnService::class.java).apply { action = ACTION_DISCONNECT },
                PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
            )
            builder.addAction(
                android.R.drawable.ic_menu_close_clear_cancel,
                getString(R.string.action_disconnect),
                disconnectIntent
            )
        }

        return builder.build()
    }

    private fun createNotificationChannel() {
        val channel = NotificationChannel(
            CHANNEL_ID,
            getString(R.string.notification_channel_name),
            NotificationManager.IMPORTANCE_LOW
        ).apply {
            description = getString(R.string.notification_channel_desc)
        }
        val nm = getSystemService(NotificationManager::class.java)
        nm.createNotificationChannel(channel)
    }

    companion object {
        const val ACTION_CONNECT = "com.github.gonfva.myownvpn.ACTION_CONNECT"
        const val ACTION_DISCONNECT = "com.github.gonfva.myownvpn.ACTION_DISCONNECT"
        const val ACTION_CLEANUP_ORPHAN = "com.github.gonfva.myownvpn.ACTION_CLEANUP_ORPHAN"

        private const val CHANNEL_ID = "my_own_vpn_status"
        private const val NOTIFICATION_ID = 1001
        private const val MAX_LOG_LINES = 200

        private val _uiState = MutableStateFlow(VpnUiState())
        val uiState: StateFlow<VpnUiState> = _uiState.asStateFlow()

        @Volatile
        private var engine: Engine? = null

        @Volatile
        private var credStore: AndroidCredentialStore? = null

        @Volatile
        private var goBackend: GoBackend? = null

        private val intentionalDisconnect = AtomicBoolean(false)
        private val revokeScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        private val wgTunnel = object : Tunnel {
            override fun getName(): String = "myownvpn"

            override fun onStateChange(newState: Tunnel.State) {
                // If Android revokes VPN permission (e.g., user tapped Disconnect in Android
                // system VPN settings), tear down the cloud VM so it isn't orphaned.
                if (newState == Tunnel.State.DOWN && !intentionalDisconnect.get()) {
                    val eng = engine ?: return
                    if (eng.state == "Connected") {
                        revokeScope.launch {
                            try {
                                eng.shutdown(60)
                            } catch (_: Exception) {
                                // Best-effort cleanup on revocation; orphan banner handles retry
                            }
                        }
                    }
                }
            }
        }

        @Synchronized
        fun ensureInitialized(context: Context) {
            if (engine != null) return
            val appCtx = context.applicationContext
            val store = AndroidCredentialStore(appCtx)
            val backend = GoBackend(appCtx)
            credStore = store
            goBackend = backend

            val tunnelBridge = object : TunnelBackend {
                override fun connect(wgConfigINI: String, serverIP: String) {
                    intentionalDisconnect.set(false)
                    val parsed = Config.parse(BufferedReader(StringReader(wgConfigINI)))
                    backend.setState(wgTunnel, Tunnel.State.UP, parsed)
                }

                override fun disconnect() {
                    intentionalDisconnect.set(true)
                    try {
                        backend.setState(wgTunnel, Tunnel.State.DOWN, null)
                    } finally {
                        intentionalDisconnect.set(false)
                    }
                }

                override fun isConnected(): Boolean {
                    return backend.getState(wgTunnel) == Tunnel.State.UP
                }

                override fun bytesSent(): Long {
                    return try {
                        backend.getStatistics(wgTunnel).totalTx()
                    } catch (_: Exception) {
                        0L
                    }
                }

                override fun bytesReceived(): Long {
                    return try {
                        backend.getStatistics(wgTunnel).totalRx()
                    } catch (_: Exception) {
                        0L
                    }
                }
            }

            val listener = object : EventListener {
                override fun onStateChange(state: String, message: String) {
                    _uiState.update { current ->
                        current.copy(
                            state = state,
                            statusMessage = message.ifBlank { state },
                            lastError = if (state == "Error") message else current.lastError
                        )
                    }
                    refreshStats()
                }

                override fun onLog(line: String) {
                    _uiState.update { current ->
                        val next = (current.logs + line).takeLast(MAX_LOG_LINES)
                        current.copy(logs = next)
                    }
                }

                override fun onError(errMsg: String) {
                    _uiState.update { it.copy(lastError = errMsg) }
                }
            }

            engine = Mobile.newEngine(appCtx.filesDir.absolutePath, tunnelBridge, store, listener)
            refreshStats()
        }

        fun refreshStats() {
            val eng = engine ?: return
            try {
                val raw = eng.sessionStatsJSON
                val obj = JSONObject(raw)
                _uiState.update { current ->
                    current.copy(
                        state = obj.optString("state", current.state),
                        provider = obj.optString("provider", current.provider),
                        region = obj.optString("region", current.region),
                        instanceType = obj.optString("instance_type", current.instanceType),
                        serverIp = obj.optString("server_ip", ""),
                        formattedTime = obj.optString("formatted_time", "00:00:00"),
                        formattedCost = obj.optString("formatted_cost", "$0.0000"),
                        hourlyRate = obj.optString("hourly_rate", ""),
                        bytesSent = obj.optLong("bytes_sent", 0L),
                        bytesReceived = obj.optLong("bytes_received", 0L),
                        hasOrphanedVm = obj.optBoolean("has_orphaned_vm", false)
                    )
                }
            } catch (_: Exception) {
                // Ignore transient JSON errors
            }
        }

        fun getConfig(): AppConfig {
            val eng = engine ?: return AppConfig()
            return AppConfig.fromJson(eng.configJSON)
        }

        fun saveConfig(cfg: AppConfig) {
            engine?.saveConfigJSON(cfg.toJson())
            refreshStats()
        }

        fun listRegions(provider: String): List<RegionOption> {
            val eng = engine ?: return emptyList()
            return RegionOption.listFromJson(eng.listRegionsJSON(provider))
        }

        fun listInstanceTypes(provider: String): List<String> {
            val eng = engine ?: return emptyList()
            val arr = JSONArray(eng.listInstanceTypesJSON(provider))
            return List(arr.length()) { arr.getString(it) }
        }

        fun credentialStore(): AndroidCredentialStore? = credStore

        fun validateCredentials(provider: String) {
            engine?.validateCredentials(provider)
        }

        fun clearError() {
            _uiState.update { it.copy(lastError = null) }
        }

        fun clearLogs() {
            _uiState.update { it.copy(logs = emptyList()) }
        }

        fun startConnect(context: Context) {
            val intent = Intent(context, MyOwnVpnService::class.java).apply {
                action = ACTION_CONNECT
            }
            context.startForegroundService(intent)
        }

        fun startDisconnect(context: Context) {
            val intent = Intent(context, MyOwnVpnService::class.java).apply {
                action = ACTION_DISCONNECT
            }
            context.startForegroundService(intent)
        }

        fun startOrphanCleanup(context: Context) {
            val intent = Intent(context, MyOwnVpnService::class.java).apply {
                action = ACTION_CLEANUP_ORPHAN
            }
            context.startForegroundService(intent)
        }
    }
}

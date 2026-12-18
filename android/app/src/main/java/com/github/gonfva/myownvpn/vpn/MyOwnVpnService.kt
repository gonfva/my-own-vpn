package com.github.gonfva.myownvpn.vpn

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.VpnService
import android.os.Build
import android.os.PowerManager
import androidx.core.app.NotificationCompat
import com.github.gonfva.myownvpn.MainActivity
import com.github.gonfva.myownvpn.R
import com.github.gonfva.myownvpn.storage.AndroidCredentialStore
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
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Android [VpnService] + Foreground Service owning the shared Go [Engine] and
 * the OS TUN interface.
 *
 * The WireGuard protocol runs in the embedded Go `wireguard-go` device inside
 * the same Go runtime (`libgojni.so`), avoiding loading a second Go runtime
 * (`libwg-go.so`) into the process.
 */
class MyOwnVpnService : VpnService() {

    private val serviceScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private var statsPollingJob: Job? = null
    private val operationInFlight = AtomicBoolean(false)
    private val cleanupInFlight = AtomicBoolean(false)
    private var wakeLock: PowerManager.WakeLock? = null

    override fun onCreate() {
        super.onCreate()
        activeService = this
        ensureInitialized(applicationContext)
        createNotificationChannel()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        activeService = this
        ensureInitialized(applicationContext)

        when (intent?.action) {
            ACTION_CONNECT -> {
                promoteToForeground("Provisioning cloud VPN...")
                acquireWakeLock()
                operationInFlight.set(true)
                _uiState.update {
                    it.copy(
                        state = "Provisioning",
                        statusMessage = "Starting cloud provisioning...",
                        lastError = null
                    )
                }
                serviceScope.launch {
                    try {
                        engine?.connect()
                        startStatsPolling()
                    } catch (e: Exception) {
                        _uiState.update { it.copy(lastError = e.message ?: "Connect failed") }
                        refreshStats()
                        releaseWakeLock()
                        stopForegroundSafely()
                    } finally {
                        operationInFlight.set(false)
                    }
                }
            }

            ACTION_DISCONNECT -> {
                promoteToForeground("Disconnecting and tearing down VM...")
                acquireWakeLock()
                operationInFlight.set(true)
                serviceScope.launch {
                    try {
                        engine?.disconnect()
                        startStatsPolling()
                    } catch (e: Exception) {
                        _uiState.update { it.copy(lastError = e.message ?: "Disconnect failed") }
                        refreshStats()
                        if (engine?.state == "Disconnected") {
                            releaseWakeLock()
                            stopForegroundSafely()
                        }
                    } finally {
                        operationInFlight.set(false)
                    }
                }
            }

            ACTION_CLEANUP_ORPHAN -> {
                if (!cleanupInFlight.compareAndSet(false, true)) {
                    return START_NOT_STICKY
                }
                promoteToForeground("Cleaning up orphaned cloud VM...")
                acquireWakeLock()
                operationInFlight.set(true)
                _uiState.update {
                    it.copy(
                        isCleaningUp = true,
                        statusMessage = "Cleaning up orphaned cloud VM...",
                        lastError = null
                    )
                }
                serviceScope.launch {
                    try {
                        engine?.cleanupOrphanedSession()
                        refreshStats()
                    } catch (e: Exception) {
                        _uiState.update { it.copy(lastError = e.message ?: "Cleanup failed") }
                    } finally {
                        cleanupInFlight.set(false)
                        operationInFlight.set(false)
                        _uiState.update {
                            it.copy(
                                isCleaningUp = false,
                                statusMessage = if (it.isDisconnected) "Ready to connect" else it.statusMessage
                            )
                        }
                        if (engine?.state == "Disconnected") {
                            releaseWakeLock()
                            stopForegroundSafely()
                        }
                    }
                }
            }
        }

        return START_NOT_STICKY
    }

    override fun onRevoke() {
        // Android revoked VPN permission (e.g., user disconnected from system VPN settings
        // or started another VPN). Tear down the cloud VM so it isn't orphaned.
        val eng = engine
        if (eng != null && eng.state != "Disconnected") {
            revokeScope.launch {
                try {
                    eng.shutdown(60)
                    refreshStats()
                } catch (_: Exception) {
                    // Best-effort cleanup on revocation; orphan banner handles retry
                }
            }
        }
        releaseWakeLock()
        super.onRevoke()
    }

    override fun onDestroy() {
        if (activeService === this) {
            activeService = null
        }
        releaseWakeLock()
        statsPollingJob?.cancel()
        serviceScope.cancel()
        super.onDestroy()
    }

    internal fun establishTunFd(
        addressCIDR: String,
        dnsCSV: String,
        allowedIPsCSV: String,
        mtu: Int
    ): Int {
        val builder = Builder()
            .setSession(getString(R.string.app_name))
            .setMtu(if (mtu > 0) mtu else 1280)

        // Exclude our own app so WireGuard's outer UDP traffic and AWS/Hetzner
        // management API calls bypass the TUN and never loop back into the VPN.
        builder.addDisallowedApplication(packageName)

        parseCidr(addressCIDR)?.let { (addr, prefix) ->
            builder.addAddress(addr, prefix)
        } ?: throw IllegalArgumentException("Invalid tunnel address CIDR: $addressCIDR")

        dnsCSV.split(",")
            .map { it.trim() }
            .filter { it.isNotEmpty() }
            .forEach { builder.addDnsServer(it) }

        allowedIPsCSV.split(",")
            .map { it.trim() }
            .filter { it.isNotEmpty() }
            .forEach { cidr ->
                parseCidr(cidr)?.let { (net, prefix) ->
                    builder.addRoute(net, prefix)
                }
            }

        val pfd = builder.establish()
            ?: throw IllegalStateException("Failed to establish Android VPN interface (VPN permission not granted)")
        return pfd.detachFd()
    }

    private fun parseCidr(cidr: String): Pair<String, Int>? {
        val parts = cidr.trim().split("/")
        if (parts.size != 2) return null
        val prefix = parts[1].toIntOrNull() ?: return null
        return parts[0].trim() to prefix
    }

    private fun startStatsPolling() {
        if (statsPollingJob?.isActive == true) return
        statsPollingJob = serviceScope.launch {
            while (isActive) {
                refreshStats()
                val st = _uiState.value
                when {
                    st.isBusy -> {
                        updateNotification(st)
                    }
                    st.isConnected -> {
                        // Provisioning/connecting completed; release CPU wake lock while tunnel runs.
                        releaseWakeLock()
                        updateNotification(st)
                    }
                    !operationInFlight.get() -> {
                        releaseWakeLock()
                        stopForegroundSafely()
                        break
                    }
                }
                delay(1000L)
            }
        }
    }

    @Synchronized
    private fun acquireWakeLock() {
        val wl = wakeLock ?: getSystemService(PowerManager::class.java)
            .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, WAKE_LOCK_TAG)
            .apply { setReferenceCounted(false) }
            .also { wakeLock = it }
        if (!wl.isHeld) {
            wl.acquire(WAKE_LOCK_TIMEOUT_MS)
        }
    }

    @Synchronized
    private fun releaseWakeLock() {
        wakeLock?.let { wl ->
            if (wl.isHeld) {
                wl.release()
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
        private const val WAKE_LOCK_TAG = "MyOwnVPN::ProvisioningWakeLock"
        private const val WAKE_LOCK_TIMEOUT_MS = 10 * 60 * 1000L // 10 minutes safety cap

        private val _uiState = MutableStateFlow(VpnUiState())
        val uiState: StateFlow<VpnUiState> = _uiState.asStateFlow()

        @Volatile
        private var activeService: MyOwnVpnService? = null

        @Volatile
        private var engine: Engine? = null

        @Volatile
        private var credStore: AndroidCredentialStore? = null

        private val revokeScope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

        @Synchronized
        fun ensureInitialized(context: Context) {
            if (engine != null) return
            val appCtx = context.applicationContext
            val store = AndroidCredentialStore(appCtx)
            credStore = store

            val tunnelBridge = object : TunnelBackend {
                override fun openTunnel(
                    addressCIDR: String,
                    dnsCSV: String,
                    allowedIPsCSV: String,
                    mtu: Int
                ): Int {
                    val svc = activeService
                        ?: throw IllegalStateException("MyOwnVpnService is not active")
                    return svc.establishTunFd(addressCIDR, dnsCSV, allowedIPsCSV, mtu)
                }

                override fun closeTunnel() {
                    // wireguard-go closes the detached TUN fd when Device.Close() runs.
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

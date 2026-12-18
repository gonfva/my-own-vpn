package com.github.gonfva.myownvpn

import android.Manifest
import android.content.pm.PackageManager
import android.net.VpnService
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.core.content.ContextCompat
import com.github.gonfva.myownvpn.ui.HomeScreen
import com.github.gonfva.myownvpn.ui.MyOwnVpnTheme
import com.github.gonfva.myownvpn.ui.SettingsScreen
import com.github.gonfva.myownvpn.vpn.MyOwnVpnService

class MainActivity : ComponentActivity() {

    private val vpnPermissionLauncher =
        registerForActivityResult(ActivityResultContracts.StartActivityForResult()) { result ->
            if (result.resultCode == RESULT_OK) {
                MyOwnVpnService.startConnect(this)
            }
        }

    private val notificationPermissionLauncher =
        registerForActivityResult(ActivityResultContracts.RequestPermission()) { _ ->
            // Proceed even if denied; VPN foreground service still works on Android.
        }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        MyOwnVpnService.ensureInitialized(applicationContext)
        requestNotificationPermissionIfNeeded()

        if (intent?.getBooleanExtra(EXTRA_AUTO_CONNECT, false) == true) {
            requestConnectWithVpnConsent()
        }

        setContent {
            MyOwnVpnTheme {
                val uiState by MyOwnVpnService.uiState.collectAsState()
                var showSettings by remember { mutableStateOf(false) }

                if (showSettings) {
                    SettingsScreen(onBack = { showSettings = false })
                } else {
                    HomeScreen(
                        uiState = uiState,
                        onConnectClick = { requestConnectWithVpnConsent() },
                        onDisconnectClick = { MyOwnVpnService.startDisconnect(this) },
                        onCleanupOrphanClick = { MyOwnVpnService.startOrphanCleanup(this) },
                        onDismissError = { MyOwnVpnService.clearError() },
                        onClearLogs = { MyOwnVpnService.clearLogs() },
                        onOpenSettings = { showSettings = true }
                    )
                }
            }
        }
    }

    override fun onResume() {
        super.onResume()
        MyOwnVpnService.refreshStats()
    }

    private fun requestConnectWithVpnConsent() {
        val prepareIntent = VpnService.prepare(this)
        if (prepareIntent != null) {
            vpnPermissionLauncher.launch(prepareIntent)
        } else {
            MyOwnVpnService.startConnect(this)
        }
    }

    private fun requestNotificationPermissionIfNeeded() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val granted = ContextCompat.checkSelfPermission(
                this,
                Manifest.permission.POST_NOTIFICATIONS
            ) == PackageManager.PERMISSION_GRANTED
            if (!granted) {
                notificationPermissionLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
    }

    companion object {
        const val EXTRA_AUTO_CONNECT = "extra_auto_connect"
    }
}

package com.github.gonfva.myownvpn.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExposedDropdownMenuBox
import androidx.compose.material3.ExposedDropdownMenuDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.MenuAnchorType
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.unit.dp
import com.github.gonfva.myownvpn.vpn.AppConfig
import com.github.gonfva.myownvpn.vpn.MyOwnVpnService
import com.github.gonfva.myownvpn.vpn.RegionOption
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

private const val STORED_SECRET_PLACEHOLDER = "Stored. Leave blank to keep it"

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(
    onBack: () -> Unit
) {
    val scope = rememberCoroutineScope()
    val initialConfig = remember { MyOwnVpnService.getConfig() }
    val credStore = remember { MyOwnVpnService.credentialStore() }

    var provider by remember { mutableStateOf(initialConfig.provider) }
    var region by remember { mutableStateOf(initialConfig.region) }
    var instanceType by remember { mutableStateOf(initialConfig.instanceType) }
    var idleEnabled by remember { mutableStateOf(initialConfig.idleTimeoutEnabled) }
    var idleMinutes by remember { mutableStateOf(initialConfig.idleTimeoutMinutes.toString()) }

    var awsAccessKey by remember {
        mutableStateOf(
            if (credStore?.hasCredentials("aws") == true) credStore.loadAWSAccessKeyID() else ""
        )
    }
    var awsSecretKey by remember { mutableStateOf("") }
    var awsStored by remember { mutableStateOf(credStore?.hasCredentials("aws") == true) }

    var hetznerToken by remember { mutableStateOf("") }
    var hetznerStored by remember { mutableStateOf(credStore?.hasCredentials("hetzner") == true) }

    var regions by remember { mutableStateOf<List<RegionOption>>(emptyList()) }
    var instanceTypes by remember { mutableStateOf<List<String>>(emptyList()) }
    var feedbackMessage by remember { mutableStateOf<String?>(null) }
    var isValidating by remember { mutableStateOf(false) }

    LaunchedEffect(provider) {
        regions = MyOwnVpnService.listRegions(provider)
        instanceTypes = MyOwnVpnService.listInstanceTypes(provider)
        if (regions.none { it.id == region } && regions.isNotEmpty()) {
            region = regions.first().id
        }
        if (instanceType !in instanceTypes && instanceTypes.isNotEmpty()) {
            instanceType = instanceTypes.first()
        }
    }

    fun persistCredentialsAndConfig(): Result<Unit> = runCatching {
        val store = credStore ?: error("Credential store not ready")
        if (provider == "aws") {
            val existingSecret = if (awsStored) store.loadAWSSecretAccessKey() else ""
            val secretToSave = awsSecretKey.trim().ifEmpty { existingSecret }
            if (awsAccessKey.isNotBlank() && secretToSave.isNotBlank()) {
                store.saveAWS(awsAccessKey.trim(), secretToSave)
                awsStored = true
                awsSecretKey = ""
            }
        } else {
            if (hetznerToken.isNotBlank()) {
                store.saveHetzner(hetznerToken.trim())
                hetznerStored = true
                hetznerToken = ""
            }
        }

        val minutes = idleMinutes.toIntOrNull()?.coerceIn(5, 480) ?: 30
        MyOwnVpnService.saveConfig(
            AppConfig(
                provider = provider,
                region = region,
                instanceType = instanceType,
                idleTimeoutEnabled = idleEnabled,
                idleTimeoutMinutes = minutes
            )
        )
    }

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text("Settings") },
                navigationIcon = {
                    IconButton(onClick = onBack) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "Back")
                    }
                }
            )
        }
    ) { padding ->
        Column(
            modifier = Modifier
                .fillMaxSize()
                .padding(padding)
                .verticalScroll(rememberScrollState())
                .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            Text("Cloud Provider", style = MaterialTheme.typography.titleSmall)
            val providers = listOf("aws" to "AWS EC2", "hetzner" to "Hetzner")
            SingleChoiceSegmentedButtonRow(modifier = Modifier.fillMaxWidth()) {
                providers.forEachIndexed { idx, (id, label) ->
                    SegmentedButton(
                        selected = provider == id,
                        onClick = { provider = id },
                        shape = SegmentedButtonDefaults.itemShape(idx, providers.size)
                    ) {
                        Text(label)
                    }
                }
            }

            if (provider == "aws") {
                OutlinedTextField(
                    value = awsAccessKey,
                    onValueChange = { awsAccessKey = it },
                    label = { Text("AWS Access Key ID") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth()
                )
                OutlinedTextField(
                    value = awsSecretKey,
                    onValueChange = { awsSecretKey = it },
                    label = { Text("AWS Secret Access Key") },
                    placeholder = {
                        Text(if (awsStored) STORED_SECRET_PLACEHOLDER else "Enter secret access key")
                    },
                    visualTransformation = PasswordVisualTransformation(),
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth()
                )
            } else {
                OutlinedTextField(
                    value = hetznerToken,
                    onValueChange = { hetznerToken = it },
                    label = { Text("Hetzner API Token") },
                    placeholder = {
                        Text(if (hetznerStored) STORED_SECRET_PLACEHOLDER else "Enter Hetzner API token")
                    },
                    visualTransformation = PasswordVisualTransformation(),
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth()
                )
            }

            // Region picker
            DropdownField(
                label = "Region",
                selectedText = regions.firstOrNull { it.id == region }?.name ?: region,
                options = regions.map { it.id to it.name },
                onSelect = { region = it }
            )

            // Instance type picker
            DropdownField(
                label = "Instance Type",
                selectedText = instanceType,
                options = instanceTypes.map { it to it },
                onSelect = { instanceType = it }
            )

            // Idle timeout
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween
            ) {
                Text("Auto-disconnect when idle", style = MaterialTheme.typography.bodyLarge)
                Switch(checked = idleEnabled, onCheckedChange = { idleEnabled = it })
            }

            if (idleEnabled) {
                OutlinedTextField(
                    value = idleMinutes,
                    onValueChange = { idleMinutes = it.filter { ch -> ch.isDigit() } },
                    label = { Text("Idle timeout (minutes, 5–480)") },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number),
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth()
                )
            }

            feedbackMessage?.let { msg ->
                Text(
                    text = msg,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.primary
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                OutlinedButton(
                    onClick = {
                        scope.launch {
                            isValidating = true
                            feedbackMessage = "Validating credentials..."
                            val result = withContext(Dispatchers.IO) {
                                persistCredentialsAndConfig().mapCatching {
                                    MyOwnVpnService.validateCredentials(provider)
                                }
                            }
                            feedbackMessage = result.fold(
                                onSuccess = { "Credentials valid!" },
                                onFailure = { "Validation failed: ${it.message}" }
                            )
                            isValidating = false
                        }
                    },
                    enabled = !isValidating,
                    modifier = Modifier.weight(1f)
                ) {
                    Text("Validate")
                }

                Button(
                    onClick = {
                        val res = persistCredentialsAndConfig()
                        res.fold(
                            onSuccess = {
                                feedbackMessage = "Saved!"
                                onBack()
                            },
                            onFailure = { feedbackMessage = "Save failed: ${it.message}" }
                        )
                    },
                    modifier = Modifier.weight(1f)
                ) {
                    Text("Save")
                }
            }

            Spacer(Modifier.height(12.dp))
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun DropdownField(
    label: String,
    selectedText: String,
    options: List<Pair<String, String>>,
    onSelect: (String) -> Unit
) {
    var expanded by remember { mutableStateOf(false) }

    ExposedDropdownMenuBox(
        expanded = expanded,
        onExpandedChange = { expanded = !expanded }
    ) {
        OutlinedTextField(
            value = selectedText,
            onValueChange = {},
            readOnly = true,
            label = { Text(label) },
            trailingIcon = { ExposedDropdownMenuDefaults.TrailingIcon(expanded = expanded) },
            modifier = Modifier
                .menuAnchor(MenuAnchorType.PrimaryNotEditable)
                .fillMaxWidth()
        )
        ExposedDropdownMenu(
            expanded = expanded,
            onDismissRequest = { expanded = false }
        ) {
            options.forEach { (id, display) ->
                DropdownMenuItem(
                    text = { Text(display) },
                    onClick = {
                        onSelect(id)
                        expanded = false
                    }
                )
            }
        }
    }
}

package ru.tinyops.turboist.nativeapp.settings.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import ru.tinyops.turboist.core.model.Project
import ru.tinyops.turboist.core.model.ProjectStatus
import ru.tinyops.turboist.nativeapp.R
import ru.tinyops.turboist.nativeapp.projects.ui.formatProjectLockDate
import ru.tinyops.turboist.nativeapp.projects.ui.projectTint
import ru.tinyops.turboist.nativeapp.settings.SettingsUiState
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle

/**
 * Focus lock settings, active lock status, and per-project lock exemptions.
 */
@Composable
internal fun RestrictionsSection(
    state: SettingsUiState,
    callbacks: SettingsCallbacks,
) {
    SettingsGroupLabel(stringResource(R.string.native_settings_restrictions_weekLockHeading))
    SettingsGroup {
        row {
            SettingsSwitchRow(
                title = stringResource(R.string.native_settings_restrictions_weekLockToggle),
                checked = state.user.weekLockEnabled,
                onCheckedChange = callbacks.onSetWeekLockEnabled,
                description = stringResource(R.string.native_settings_restrictions_weekLockDescription),
            )
        }
    }

    SettingsGroupLabel(stringResource(R.string.native_settings_restrictions_statusHeading))
    SettingsGroup {
        row {
            LockStatusRow(
                title = stringResource(R.string.native_settings_restrictions_todayLockTitle),
                active = state.todayLockActive,
                untilMillis = state.user.todayLockUntil,
            )
        }
        row {
            LockStatusRow(
                title = stringResource(R.string.native_settings_restrictions_weekLockTitle),
                active = state.weekLockActive,
                untilMillis = state.user.weekLockUntil,
            )
        }
    }

    if (state.lockedProjects.isNotEmpty()) {
        SettingsGroupLabel(stringResource(R.string.native_settings_restrictions_projectLocksHeading))
        SettingsGroup {
            for (project in state.lockedProjects) {
                val untilMillis = project.workLockedUntil ?: continue
                row {
                    LockedProjectRow(project = project, untilMillis = untilMillis)
                }
            }
        }
    }

    val openProjects = state.knownProjects.filter { it.status == ProjectStatus.OPEN }
    SettingsGroupLabel(stringResource(R.string.native_settings_restrictions_exemptionsHeading))
    Text(
        text = stringResource(R.string.native_settings_restrictions_exemptionsDescription),
        style = MaterialTheme.typography.bodySmall,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 32.dp, end = 32.dp, bottom = 8.dp),
    )
    SettingsGroup {
        if (openProjects.isEmpty()) {
            row {
                ListItem(
                    headlineContent = {
                        Text(
                            text = stringResource(R.string.native_settings_restrictions_noProjects),
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    },
                    colors = groupRowColors(),
                )
            }
        } else {
            for (project in openProjects) {
                row {
                    ProjectExemptionRow(
                        project = project,
                        onTodayExemptChange = { callbacks.onSetProjectTodayLockExempt(project.localId, it) },
                        onWeekExemptChange = { callbacks.onSetProjectWeekLockExempt(project.localId, it) },
                    )
                }
            }
        }
    }
}

@Composable
private fun LockStatusRow(
    title: String,
    active: Boolean,
    untilMillis: Long?,
) {
    val summary =
        if (active && untilMillis != null) {
            stringResource(R.string.native_settings_restrictions_lockActive, formatLockUntil(untilMillis))
        } else {
            stringResource(R.string.native_settings_restrictions_lockInactive)
        }
    ListItem(
        headlineContent = { Text(title) },
        supportingContent = { Text(summary) },
        colors = groupRowColors(),
    )
}

@Composable
private fun LockedProjectRow(
    project: Project,
    untilMillis: Long,
) {
    val dotColor = projectTint(project.color) ?: MaterialTheme.colorScheme.outline
    val unlockDate = Instant.ofEpochMilli(untilMillis).atZone(ZoneId.systemDefault()).toLocalDate()
    val summary =
        stringResource(R.string.native_settings_restrictions_projectLockUntil, formatProjectLockDate(unlockDate))
    ListItem(
        leadingContent = {
            Box(
                modifier =
                    Modifier
                        .size(10.dp)
                        .background(color = dotColor, shape = CircleShape),
            )
        },
        headlineContent = {
            Text(
                text = project.title,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
        },
        supportingContent = { Text(summary) },
        colors = groupRowColors(),
    )
}

@Composable
private fun ProjectExemptionRow(
    project: Project,
    onTodayExemptChange: (Boolean) -> Unit,
    onWeekExemptChange: (Boolean) -> Unit,
) {
    val dotColor = projectTint(project.color) ?: MaterialTheme.colorScheme.outline
    val todayLabel = stringResource(R.string.native_settings_restrictions_exemptToday)
    val weekLabel = stringResource(R.string.native_settings_restrictions_exemptWeek)
    Row(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Box(
            modifier =
                Modifier
                    .size(10.dp)
                    .background(color = dotColor, shape = CircleShape),
        )
        Text(
            text = project.title,
            style = MaterialTheme.typography.bodyLarge,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f),
        )
        CompactSwitch(
            label = todayLabel,
            accessibilityLabel = "${project.title} $todayLabel",
            checked = project.todayLockExempt,
            onCheckedChange = onTodayExemptChange,
        )
        CompactSwitch(
            label = weekLabel,
            accessibilityLabel = "${project.title} $weekLabel",
            checked = project.weekLockExempt,
            onCheckedChange = onWeekExemptChange,
        )
    }
}

@Composable
private fun CompactSwitch(
    label: String,
    accessibilityLabel: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
) {
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        Text(
            text = label,
            style = MaterialTheme.typography.labelSmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        Switch(
            checked = checked,
            onCheckedChange = onCheckedChange,
            modifier = Modifier.semantics { contentDescription = accessibilityLabel },
        )
    }
}

private fun formatLockUntil(untilMillis: Long): String {
    val zoned = Instant.ofEpochMilli(untilMillis).atZone(ZoneId.systemDefault())
    return LOCK_UNTIL_FORMATTER.format(zoned)
}

private val LOCK_UNTIL_FORMATTER: DateTimeFormatter = DateTimeFormatter.ofLocalizedDateTime(FormatStyle.SHORT)

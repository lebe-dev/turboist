package ru.tinyops.turboist.nativeapp.updates

import android.content.Context
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.NetworkType
import androidx.work.PeriodicWorkRequest
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import java.util.concurrent.TimeUnit

/**
 * A release check run by the system rather than by the app.
 *
 * The check is what the coordinator already knows how to do; the only thing this
 * adds is an entry point for a process that was started for the job and has no
 * screen. The coordinator is built from the dependency graph when the job runs,
 * not captured when it was enqueued, because neither the process nor the user's
 * settings are guaranteed to be the same by then.
 *
 * The result is always success: a refused or unreachable GitHub is not made
 * better by an immediate retry, and the next run of the repeating job is the
 * retry. The coordinator records how the check went, which is what the settings
 * screen shows.
 */
class UpdateCheckWorker(
    appContext: Context,
    parameters: WorkerParameters,
    private val updates: UpdateCoordinator,
) : CoroutineWorker(appContext, parameters) {
    override suspend fun doWork(): Result {
        updates.runScheduledCheck()
        return Result.success()
    }
}

/** The repeating check that survives the app's process. */
interface UpdateSchedule {
    /** Makes sure the repeating check exists. Calling it again does not add a second one. */
    fun keepChecking()

    /** Drops the repeating check. What turning automatic checks off means to the background. */
    fun stopChecking()
}

/**
 * The [UpdateSchedule] as the platform's own job scheduler runs it.
 *
 * The interval is the system's choice as much as the app's: a periodic job is
 * batched with everything else on the device. Twelve hours is the intent, not a
 * promise, and a check the user asks for by hand runs immediately instead.
 */
class WorkManagerUpdateSchedule(
    private val workManager: WorkManager,
) : UpdateSchedule {
    override fun keepChecking() {
        workManager.enqueueUniquePeriodicWork(
            WORK_NAME,
            // Keeping the existing job rather than replacing it is what makes this
            // safe to call on every launch or settings change: replacing restarts
            // the interval, and an app opened often would never reach the end of it.
            ExistingPeriodicWorkPolicy.KEEP,
            PeriodicWorkRequest
                .Builder(UpdateCheckWorker::class.java, INTERVAL_HOURS, TimeUnit.HOURS)
                .setConstraints(
                    Constraints
                        .Builder()
                        .setRequiredNetworkType(NetworkType.CONNECTED)
                        .build(),
                )
                .build(),
        )
    }

    override fun stopChecking() {
        workManager.cancelUniqueWork(WORK_NAME)
    }

    companion object {
        /** The unique name the repeating check is enqueued under. */
        const val WORK_NAME: String = "turboist-update-check"

        /** How often an app left alone looks for a new release. */
        const val INTERVAL_HOURS: Long = 12
    }
}

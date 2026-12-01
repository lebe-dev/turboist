package ru.tinyops.turboist.nativeapp.switcher

import android.app.Application
import androidx.room.Room
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import ru.tinyops.turboist.core.database.TurboistDatabase
import ru.tinyops.turboist.core.database.entity.ContextRow
import ru.tinyops.turboist.core.database.entity.ProjectRow
import ru.tinyops.turboist.core.model.ProjectStatus
import kotlin.test.assertEquals

/**
 * What the quick switcher finds in the replica, beyond the word index.
 *
 * The switcher answers with a rank as well as a row, because it interleaves
 * projects and tasks by where the words hit. A project found by its folded name
 * is a title hit and has to lead one the index found in a description, even
 * though only the index produced that one.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], application = Application::class)
class ReplicaQuickSwitcherRepositoryTest {
    private lateinit var db: TurboistDatabase
    private lateinit var repository: ReplicaQuickSwitcherRepository
    private var contextLocalId: Long = 0

    @Before
    fun openReplica() =
        runTest {
            db =
                Room.inMemoryDatabaseBuilder(RuntimeEnvironment.getApplication(), TurboistDatabase::class.java)
                    .build()
            contextLocalId =
                db.contexts().insert(ContextRow(name = "Work", createdAt = NOW, updatedAt = NOW))
            repository = ReplicaQuickSwitcherRepository(db.search(), db.projects())
        }

    @After
    fun closeReplica() {
        db.close()
    }

    private suspend fun givenProject(
        title: String,
        status: ProjectStatus = ProjectStatus.OPEN,
        description: String = "",
        updatedAt: Long = NOW,
    ): Long =
        db.projects().insert(
            ProjectRow(
                contextLocalId = contextLocalId,
                title = title,
                description = description,
                status = status,
                createdAt = NOW,
                updatedAt = updatedAt,
            ),
        )

    private suspend fun projectRows(typed: String): List<Pair<String, Int>> =
        repository.search(typed).projects.map { (it.row as SwitcherRow.ProjectRow).project.title to it.rank }

    @Test
    fun `a name written in parts is found by its joined spelling`() =
        runTest {
            givenProject("V-Board")
            givenProject("Website")

            assertEquals(listOf("V-Board" to 0), projectRows("vboard"))
        }

    @Test
    fun `a folded title match leads a project the index found in its description`() =
        runTest {
            givenProject("Notes")
            givenProject("V-Board")
            givenProject("Something", description = "vboard")

            assertEquals(listOf("V-Board" to 0, "Something" to 2), projectRows("vboard"))
        }

    companion object {
        /** 2024-03-09T12:34:56.789Z, the reference instant the wire format is written against. */
        private const val NOW: Long = 1_709_987_696_789L
    }
}

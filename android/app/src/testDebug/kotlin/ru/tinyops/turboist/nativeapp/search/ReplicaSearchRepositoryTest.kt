package ru.tinyops.turboist.nativeapp.search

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
 * What the search screen finds in the replica, beyond what the word index alone
 * can answer.
 *
 * A project named "V-Board" is indexed as two words, so the joined spelling a
 * person types reaches no token. The repository compares folded names as well,
 * and these cases run against the real database because both halves matter: the
 * index's answer, and the rows it never saw.
 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [34], application = Application::class)
class ReplicaSearchRepositoryTest {
    private lateinit var db: TurboistDatabase
    private lateinit var repository: ReplicaSearchRepository
    private var contextLocalId: Long = 0

    @Before
    fun openReplica() =
        runTest {
            db =
                Room.inMemoryDatabaseBuilder(RuntimeEnvironment.getApplication(), TurboistDatabase::class.java)
                    .build()
            contextLocalId =
                db.contexts().insert(ContextRow(name = "Work", createdAt = NOW, updatedAt = NOW))
            repository = ReplicaSearchRepository(db.search(), db.projects())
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

    private suspend fun findProjects(typed: String): List<String> =
        repository.search(typed, SearchFilters(kind = SearchKind.PROJECTS)).projects.map { it.title }

    @Test
    fun `a name written in parts is found by its joined spelling`() =
        runTest {
            givenProject("V-Board")
            givenProject("Website")

            assertEquals(listOf("V-Board"), findProjects("vboard"))
        }

    @Test
    fun `a name the index already found is not listed twice`() =
        runTest {
            givenProject("Website")

            assertEquals(listOf("Website"), findProjects("website"))
        }

    companion object {
        /** 2024-03-09T12:34:56.789Z, the reference instant the wire format is written against. */
        private const val NOW: Long = 1_709_987_696_789L
    }
}

package notifications

import (
	"time"

	"github.com/moodiness/polyfin/internal/i18n"
	"github.com/moodiness/polyfin/internal/tasks"
)

// TaskJSON is a run of a scheduled task that ended: the task, by its ID
// as Jellyfin apps know it, its key, and its name, description and
// category in the server language; how the run ended, "done", "failed" or
// "cancelled"; when it started and ended, and how long it ran, in
// seconds; and its error, null when it has none.
type TaskJSON struct {
	ID          string    `json:"id"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Category    string    `json:"category"`
	Result      string    `json:"result"`
	StartedAt   time.Time `json:"startedAt"`
	EndedAt     time.Time `json:"endedAt"`
	Duration    float64   `json:"duration"`
	Error       *string   `json:"error"`
}

// The results of a run (see TaskJSON).
const (
	TaskDone      = "done"
	TaskFailed    = "failed"
	TaskCancelled = "cancelled"
)

// taskResults map how a run ended to TaskJSON's results.
var taskResults = map[tasks.Status]string{tasks.Completed: TaskDone, tasks.Failed: TaskFailed, tasks.Cancelled: TaskCancelled}

// TaskEnded tells the server's targets and administrators' own that a
// run of a scheduled task ended, once the targets are read. It returns
// at once.
func (s *Service) TaskEnded(ended tasks.Ended) {
	ev := s.taskEvent(ended)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spawn(func() {
		select {
		case <-s.loaded:
		case <-s.ctx.Done():
			return
		}
		s.dispatchAdministrators(ev)
	})
}

// taskEvent tells of a run that ended, in the server language.
func (s *Service) taskEvent(ended tasks.Ended) Event {
	ev := s.newEvent(TaskCompleted)
	info := ended.Describe(s.accounts.Settings().Language)
	length := ended.End.Sub(ended.Start)
	task := &TaskJSON{ID: info.ID, Key: info.Key, Name: info.Name, Description: info.Description, Category: info.Category,
		Result: taskResults[ended.Status], StartedAt: ended.Start.UTC(), EndedAt: ended.End.UTC(), Duration: length.Seconds()}
	if ended.Error != "" {
		task.Error = &ended.Error
	}
	ev.Task = task
	switch task.Result {
	case TaskFailed:
		ev.Title = s.phrase(i18n.Text{"Task failed: %s", "Échec de la tâche\u202f: %s", "Aufgabe fehlgeschlagen: %s", "Tarea fallida: %s", "Attività non riuscita: %s", "Falha na tarefa: %s"}, info.Name)
		ev.Message = s.phrase(i18n.Text{"It stopped after %s on an error: %s", "Elle s’est arrêtée au bout de %s sur une erreur\u202f: %s", "Sie wurde nach %s durch einen Fehler beendet: %s", "Se detuvo tras %s por un error: %s", "Si è fermata dopo %s per un errore: %s", "Ela parou após %s por um erro: %s"},
			clock(length), ended.Error)
	case TaskCancelled:
		ev.Title = s.phrase(i18n.Text{"Task cancelled: %s", "Tâche annulée\u202f: %s", "Aufgabe abgebrochen: %s", "Tarea cancelada: %s", "Attività annullata: %s", "Tarefa cancelada: %s"}, info.Name)
		// A cancelled run has an error when the time limit of its trigger
		// passed (see tasks.Result).
		cancelled := i18n.Text{"It was cancelled after %s.", "Elle a été annulée au bout de %s.", "Sie wurde nach %s abgebrochen.", "Se canceló tras %s.", "È stata annullata dopo %s.", "Ela foi cancelada após %s."}
		if ended.Error != "" {
			cancelled = i18n.Text{"It was cancelled after %s, when the time limit of its trigger passed.",
				"Elle a été annulée au bout de %s, la limite de temps de son déclencheur étant atteinte.",
				"Sie wurde nach %s abgebrochen, als das Zeitlimit ihres Auslösers erreicht war.",
				"Se canceló tras %s, al alcanzar el límite de tiempo de su activador.",
				"È stata annullata dopo %s, raggiunto il limite di tempo del suo attivatore.",
				"Ela foi cancelada após %s, ao atingir o limite de tempo do seu gatilho."}
		}
		ev.Message = s.phrase(cancelled, clock(length))
	default:
		ev.Title = s.phrase(i18n.Text{"Task done: %s", "Tâche terminée\u202f: %s", "Aufgabe erledigt: %s", "Tarea terminada: %s", "Attività completata: %s", "Tarefa concluída: %s"}, info.Name)
		ev.Message = s.phrase(i18n.Text{"It ran for %s.", "Elle a duré %s.", "Sie lief %s lang.", "Duró %s.", "È durata %s.", "Ela durou %s."}, clock(length))
	}
	ev.URL = s.adminLink("/system/schedule")
	return ev
}

// jellyfinTaskStatuses name how a run ended as Jellyfin's
// TaskCompletionStatus does.
var jellyfinTaskStatuses = map[string]string{TaskDone: "Completed", TaskFailed: "Failed", TaskCancelled: "Cancelled"}

// addJellyfinTask adds what Jellyfin's webhook plugin tells of a run that
// ended to body.
func addJellyfinTask(body map[string]any, task TaskJSON) {
	body["TaskId"], body["TaskName"], body["TaskDescription"], body["TaskCategory"], body["TaskState"] = task.ID, task.Name, task.Description, task.Category, "Idle"
	body["ResultId"], body["ResultKey"], body["ResultName"], body["ResultStatus"] = task.ID, task.Key, task.Name, jellyfinTaskStatuses[task.Result]
	body["StartTime"], body["EndTime"] = task.StartedAt, task.EndedAt
	body["ResultErrorMessage"], body["ResultLongErrorMessage"] = task.Error, task.Error
}

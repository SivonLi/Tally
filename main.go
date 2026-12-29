package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"tally/internal/assessment"
	"tally/internal/calc"
	"tally/internal/excel"
	"tally/internal/importer"
	"tally/internal/pipeline"
	"tally/internal/school"
	"tally/internal/store"
	"tally/internal/sync"
	"tally/internal/updater"
	"tally/locales"
)

type app struct {
	win                 *mygo.Window
	mainCtx             *ui.Context
	settingsCtx         *ui.Context
	rev                 *ui.Signal[uint64]
	dirtyRev            *ui.Signal[uint64]
	settingsRev         *ui.Signal[uint64]
	dataDir             string
	language            string
	store               *store.Store
	plans               []store.Plan
	versions            []store.PlanVersion
	selectedPlanID      string
	versionIndex        int
	sidebarWidth        float32
	loadError           string
	planError           string
	planMessage         string
	planConfig          assessment.Config
	planConfigVersionID int64
	planConfigBaseline  string
	planSaveChoice      planSaveChoice
	planFieldSeq        int

	published                    []publishedVersion
	assessments                  []store.AssessmentOverview
	selectedAssessmentID         int64
	assessmentContext            store.AssessmentContext
	assessmentRun                store.ResultRun
	assessmentRows               []store.StoredResultRow
	assessmentPersonal           []store.StoredPersonalScore
	assessmentBusy               bool
	assessmentMessage            string
	assessmentError              string
	batchSidebarWidth            float32
	assessmentResultTab          int
	assessmentSubjectFilter      string
	assessmentRuns               []store.AssessmentRunSummary
	assessmentRunID              int64
	assessmentRunChosen          bool
	assessmentOfficialStale      bool
	assessmentOfficialStaleItems []string
	resultSelection              *ui.Set[string]
	classSelection               *ui.Set[string]
	teacherSelection             *ui.Set[string]
	resultDetailOpen             bool
	resultDetail                 resultDetail
	calculateVersion             string
	zeroOpen                     bool
	zeroIssues                   []calc.ZeroTargetIssue
	zeroValues                   map[string]*float64
	zeroExcluded                 map[string]bool
	zeroReason                   string
	zeroError                    string
	zeroMode                     string
	runCompareOpen               bool
	runCompareBaseID             int64
	runCompareTargetID           int64
	runCompareOnlyChanged        bool
	runCompareTab                int
	runCompareDiff               *pipeline.RunDiff
	runCompareError              string
	qualityFixOpen               bool
	qualityFixExamID             int64
	qualityFixCohortID           int64
	qualityFixExamName           string
	qualityFixStudentID          int64
	qualityFixStudentNo          string
	qualityFixStudentName        string
	qualityFixIssue              store.ExamQualityIssue
	qualityFixTrack              string
	qualityFixSubject            string
	qualityFixScore              float64
	qualityFixFlag               string
	qualityFixError              string

	analysisTabIndex                int
	analysisTeacherName             string
	analysisClassID                 int64
	analysisSubject                 string
	analysisStudentID               int64
	analysisSelectedExamIDs         map[int64]bool
	analysisComparisonAssessmentIDs map[int64]bool
	analysisTeacherResult           store.TeacherTrendResult
	analysisClassResult             store.ClassTrendResult
	analysisSubjectResult           store.SubjectComparisonResult
	analysisStudentResult           store.StudentTrackResult
	analysisComparisonResult        store.AssessmentComparisonResult
	analysisMessage                 string
	analysisError                   string

	now                       func() time.Time
	page                      pageID
	systemAcademicYear        int
	academicYearStart         int
	cohorts                   []store.Cohort
	cohortStages              []store.CohortStage
	selectedCohortID          string
	selectedStageID           int64
	selectedRosterKey         string
	selectedRosterKeyExplicit bool
	stageRosterPeriods        []store.RosterPeriod
	stageBackfillUnlocked     bool
	splitPhaseOpen            bool
	splitPhaseLabel           string
	splitPhaseError           string
	cohortAssignTermFilter    string
	classVariantSubject       string
	classVariantValue         string
	cohortsCollapsed          bool
	stageCounts               store.StageCounts
	stageClasses              []string
	cohortSidebarWidth        float32
	prevPhaseClasses          map[int64]string
	newCohortOpen             bool
	newCohortYear             float64
	newCohortKeepG3           bool
	newCohortError            string
	settingsError             string
	dataQuery                 string
	dataClassFilter           int64
	dataTrackFilter           string
	dataStatusFilter          string
	teacherQuery              string
	groupQuery                string
	groupSubjectFilter        string
	baselineQuery             string
	baselineClassFilter       int64
	importQuery               string
	dataBusy                  bool
	dataError                 string
	dataMessage               string
	classes                   []store.SchoolClass
	students                  []store.DataStudent
	studentsTotal             int
	studentPage               int
	studentPageSize           int
	selectedStudentID         int64
	studentDetail             store.DataStudent
	studentDetailOpen         bool
	teachers                  []store.DataTeacher
	teachingGroups            []store.DataTeachingGroup
	baselines                 []store.BaselineRow
	importRuns                []store.ImportRun
	subjects                  []store.Subject
	tracks                    []store.Track
	subjectDrafts             []store.Subject
	trackDrafts               []store.Track
	facultyTab                int
	backups                   []store.BackupInfo
	restoreBackupName         string
	restoreOpen               bool
	importDBOpen              bool
	importDBPath              string
	resetDBOpen               bool
	secrets                   secretStore
	syncSettings              store.SyncSettings
	syncBaseline              store.SyncSettings
	syncBaselineSet           bool
	syncWebDAVPassword        string
	syncWebDAVPassBase        string
	syncPackagePassword       string
	syncPkgPassBase           string
	syncLoaded                bool
	syncBusy                  bool
	syncMessage               string
	syncError                 string
	syncRemoteStatus          *sync.RemoteStatus
	syncConflictOpen          bool
	syncUploadConflictOpen    bool
	syncUploadConflictDevice  string
	syncUploadConflictTime    string
	syncUploadForceOverwrite  bool
	importWizard              *importWizardState
	importRunID               int64
	importDetail              *store.ImportRunDetail

	exams                   []store.Exam
	selectedExamID          int64
	examCohortID            int64
	exam                    store.Exam
	examCohort              store.ExamCohort
	examAssessment          store.Assessment
	examAssessmentFound     bool
	examTierKeys            []string
	examClasses             []store.SchoolClass
	examTeachingGroups      []store.DataTeachingGroup
	examTab                 int
	examAssessSubTab        int
	examCompareMode         int
	examListTypeFilter      int
	examListGradeFilter     string
	examListStatusFilter    int
	examListQuery           string
	examListYearFilter      int
	examScores              []store.ExamScoreRow
	examScoresTotal         int
	examScoreSheet          []store.ExamScoreSheetRow
	examScoreSheetTotal     int
	examScoreTrack          string
	examScoreStatus         string
	examScoreSortBy         string
	examScoreSortAsc        bool
	examScorePage           int
	examScorePageSize       int
	examScoresStatsOpen     bool
	examScoreSummaries      []store.ExamScoreSummary
	examScoreBands          []store.ExamScoreBand
	examClassAverages       []store.ExamClassAverage
	examCutoffImpacts       []store.ExamCutoffImpact
	examSubjectCutoffs      []store.ExamSubjectCutoff
	examTierCutoffs         []store.ExamTierCutoff
	examCutoffTrack         string
	examCutoffShowPass      bool
	examCutoffShowPassInit  bool
	examCutoffModalOpen     bool
	examCutoffModalTrack    string
	examCutoffTierDrafts    map[string]map[string]*float64
	examCutoffSubjDrafts    map[string]map[string]map[string]*float64
	examTargets             []store.AssessmentClassTarget
	examTargetsScope        int
	examWalkingTargets      []store.AssessmentWalkingTarget
	examWalkingTargetDrafts map[int64]*float64
	examQuality             []store.ExamQualityIssue
	examPrep                store.ExamPrepStatus
	examScoreQuery          string
	examScoreSubject        string
	examScoreClass          int64
	examBusy                bool
	examError               string
	examMessage             string
	newExamOpen             bool
	newExamYear             float64
	newExamTerm             int
	newExamType             int
	newExamName             string
	newExamDate             time.Time
	newExamCohorts          map[int64]bool
	newExamRosterKeys       map[int64]string
	newExamMarks            map[int64]map[string]float64
	examDefaultTrack        string
	examTargetDrafts        map[string]*float64
	autoTargetOpen          bool
	autoTargetPreview       []store.GeneratedClassTarget
	autoTargetError         string
	autoTargetQingbei       float64
	autoTargetC9            float64
	autoTarget985           float64
	autoTarget211           float64
	autoTargetSpecial       float64
	autoTargetUndergrad     float64
	autoTargetIncludeTies   bool
	lastPage                pageID

	settingsWin            *mygo.Window
	settingsOpen           bool
	appearance             string
	settingsPageID         string
	settingsGuardOpen      bool
	settingsPendingTab     string
	settingsPendingClose   bool
	sidebarManualCompact   *bool
	sidebarAutoCompact     bool
	mainToast              string
	settingsToast          string
	workspaceSummary       store.WorkspaceSummary
	workspaceSummaryLoaded bool
	baseDataTab            int
	importReturn           *importReturnContext
	importCenterTab        int
	importCenterScope      int
	importCenterExamID     int64
	importCenterWorkbook   *importer.Workbook
	importCenterFilePath   string
	importCenterFileName   string
	importCenterSheets     []importer.SheetClassification
	importCenterReading    bool
	importCenterError      string
	importUndoConfirmOpen  bool
	importCanUndo          map[int64]bool
	importUndoReason       map[int64]string
	unsavedGuardOpen       bool
	pendingNavAction       func()
	sofficePath            string
	sofficeDraft           string
	sofficeStatus          excel.SofficeStatus
	sofficeChecked         bool

	updaterMgr              *updater.Manager
	updateSnapshot          updater.Snapshot
	updateNotifiedVersion   string
	aboutError              string
	aboutInstallConfirmOpen bool
	aboutMarkdownOpts       markdown.Options

	// Wave A: 全校统一导航、总览驾驶舱与年级档案生命周期状态
	schoolOverview                 store.SchoolOverview
	schoolOverviewLoaded           bool
	teacherOccupancy               []store.TeacherOccupancy
	teacherOccupancyFilter         string
	teacherSubjectFilter           string
	selectedTeacherID              int64
	teacherProfile                 store.TeacherProfile
	teacherProfileOpen             bool
	teacherProfileLoading          bool
	teacherProfileReqID            int64
	teacherProfileError            string
	teacherProfileReturnCohort     int64
	teacherProfileCache            map[int64]store.TeacherProfile
	teacherChartHover              int
	teacherCohortExpanded          map[int64]bool
	editTeacherOpen                bool
	editTeacherNo                  string
	editTeacherName                string
	editTeacherSubject             string
	editTeacherNote                string
	editTeacherError               string
	newTeacherOpen                 bool
	newTeacherNo                   string
	newTeacherName                 string
	newTeacherSubject              string
	newTeacherError                string
	cohortArchiveFilter            int
	scrollStates                   map[string]*ui.ScrollState
	cohortDetailOpen               bool
	cohortDetailTab                int
	cohortStudentsSubTab           int
	cohortStudentsHasNo            bool
	cohortBaselineSummary          store.CohortBaselineSummary
	cohortBaselineSummaryLoaded    bool
	cohortBaselineClearConfirmOpen bool
	cohortBaselineAlertsOpen       bool
	cohortBaselineScope            int
	walkingMergeOpen               bool
	walkingMergeSubject            string
	walkingMergeLeadChoice         string
	walkingMergeMemberChoice       string
	walkingMergeNote               string
	walkingMergeError              string
	cohortAssignments              []store.TeachingAssignmentRow
	cohortExams                    []store.Exam
	cohortAssessments              []store.AssessmentOverview
	promoteOpen                    bool
	promoteToPhase                 string
	promoteYear                    float64
	promoteMode                    string
	promoteError                   string
	graduateOpen                   bool
	graduatePreview                store.GraduatePreview
	graduateError                  string
	newClassOpen                   bool
	newClassName                   string
	newClassTrack                  string
	newClassRoom                   string
	newClassError                  string
	headTeacherOpen                bool
	headTeacherClassID             int64
	headTeacherClassName           string
	headTeacherID                  int64
	headTeacherChoice              string
	headTeacherWarning             *store.CrossGradeWarning
	headTeacherError               string
	classTrendOpen                 bool
	classTrendNodes                []store.ClassChainNode
	classTrendResult               store.ClassTrendResult
	classTrendError                string
	newWalkingGroupOpen            bool
	newWalkingSubject              string
	newWalkingName                 string
	newWalkingError                string
	walkingStudentsOpen            bool
	walkingGroupID                 int64
	walkingGroupName               string
	walkingStudents                []store.DataStudent
	walkingCandidateStudents       []store.DataStudent
	walkingAddStudentChoice        string
	walkingStudentsError           string
	assignTeacherOpen              bool
	assignGroupID                  int64
	assignGroupChoice              string
	assignTeacherChoice            string
	assignWarning                  *store.CrossGradeWarning
	assignError                    string
	newStudentOpen                 bool
	newStudentNo                   string
	newStudentName                 string
	newStudentClassChoice          string
	newStudentTrackChoice          string
	newStudentEntryTotal           float64
	newStudentError                string
	studentProfile                 store.StudentProfile
	studentProfileOpen             bool
	studentProfileLoading          bool
	studentProfileReqID            int64
	studentProfileError            string
	studentProfileCache            map[int64]store.StudentProfile
	studentProfileStack            []studentProfileNavEntry
	studentSelectedExamIdx         int
	studentChartMetric             int
	studentChartSubjects           []string
	studentChartHover              int
	studentEventModalOpen          bool
	studentEventClasses            []store.SchoolClass
	studentEventType               string
	studentEventClassChoice        string
	studentEventTrackChoice        string
	studentEventElective           string
	studentEventForeignLang        string
	studentEventStatusChoice       string
	studentEventNote               string
	studentEventError              string
	baselineEditOpen               bool
	baselineEditScope              string
	baselineEditClassChoice        string
	baselineEditSubjectChoice      string
	baselineEditAverage            float64
	baselineEditRatio              float64
	baselineEditError              string
}

func (a *app) ensureSignals() {
	if a.rev == nil {
		a.rev = ui.NewSignal[uint64](0)
	}
	if a.dirtyRev == nil {
		a.dirtyRev = ui.NewSignal[uint64](0)
	}
	if a.settingsRev == nil {
		a.settingsRev = ui.NewSignal[uint64](0)
	}
	if a.resultSelection == nil {
		a.resultSelection = ui.NewSet[string]()
	}
	if a.classSelection == nil {
		a.classSelection = ui.NewSet[string]()
	}
	if a.teacherSelection == nil {
		a.teacherSelection = ui.NewSet[string]()
	}
}

func (a *app) bump() {
	a.ensureSignals()
	a.rev.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *app) bumpDirty() {
	a.ensureSignals()
	a.dirtyRev.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *app) bumpSettings() {
	a.ensureSignals()
	a.settingsRev.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *app) postMain(fn func()) {
	if fn == nil {
		return
	}
	if a.mainCtx != nil {
		a.mainCtx.Post(fn)
		return
	}
	if a.win != nil {
		a.win.Update(fn)
		return
	}
	fn()
}

func (a *app) postSettings(fn func()) {
	if fn == nil {
		return
	}
	if a.settingsCtx != nil {
		a.settingsCtx.Post(fn)
		return
	}
	if a.settingsWin != nil {
		a.settingsWin.Update(fn)
		return
	}
	fn()
}

func (a *app) notifyMain(message string) {
	if message == "" {
		return
	}
	a.mainToast = message
	if a.mainCtx != nil {
		msg := message
		a.mainToast = ""
		a.mainCtx.AddToast(ui.Toast{Title: msg})
	}
	a.bump()
}

func (a *app) notifyMainError(message string) {
	if message == "" {
		return
	}
	a.mainToast = message
	if a.mainCtx != nil {
		msg := message
		a.mainToast = ""
		a.mainCtx.AddToast(ui.Toast{Title: msg, Type: "error"})
	}
	a.bump()
}

// defaultSaveDialogPath 为文件保存对话框提供默认可写目录（优先下载目录，避免 macOS 退回只读根目录 /）。
func defaultSaveDialogPath(filename string) string {
	clean := filepath.Base(strings.TrimSpace(filename))
	if clean == "" || clean == "." || clean == string(filepath.Separator) {
		clean = "Tally.xlsx"
	}
	for _, kind := range []mygo.PathName{mygo.PathDownloads, mygo.PathDocuments, mygo.PathDesktop} {
		if dir, err := mygo.App.Path(kind); err == nil && strings.TrimSpace(dir) != "" {
			if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
				return filepath.Join(dir, clean)
			}
		}
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, clean)
	}
	return clean
}

func (a *app) notifySettings(message string) {
	if message == "" {
		return
	}
	a.settingsToast = message
	if a.settingsCtx != nil {
		msg := message
		a.settingsToast = ""
		a.settingsCtx.AddToast(ui.Toast{Title: msg})
	}
	a.bumpSettings()
}

func (a *app) initProfileState() {
	if a.studentProfileCache == nil {
		a.studentProfileCache = map[int64]store.StudentProfile{}
	}
	if a.teacherProfileCache == nil {
		a.teacherProfileCache = map[int64]store.TeacherProfile{}
	}
	if a.teacherCohortExpanded == nil {
		a.teacherCohortExpanded = map[int64]bool{}
	}
	if !a.studentProfileOpen {
		a.studentSelectedExamIdx = -1
		a.studentChartHover = -1
	}
	if !a.teacherProfileOpen {
		a.teacherChartHover = -1
	}
}

func (a *app) load() {
	a.initProfileState()
	ctx := context.Background()
	dir := a.dataDir
	if dir == "" {
		var err error
		dir, err = mygo.App.Path(mygo.PathUserData)
		if err != nil {
			a.loadError = err.Error()
			return
		}
	}
	opened, err := store.Open(ctx, filepath.Join(dir, "tally.db"))
	if err != nil {
		a.loadError = err.Error()
		return
	}
	a.store = opened
	a.dataDir = dir
	a.systemAcademicYear = school.AcademicYearStart(a.nowValue())
	a.academicYearStart, err = opened.CurrentAcademicYear(ctx, a.systemAcademicYear)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	if _, err := opened.EnsureDefaultPlan(ctx); err != nil {
		a.loadError = err.Error()
		return
	}
	a.reloadPlans(ctx)
	a.reloadCohorts(ctx)
	a.reloadExams(ctx)
	a.reloadAssessments(ctx)
	a.reloadSchoolSettings(ctx)
	if syncSet, err := opened.GetSyncSettings(ctx); err == nil {
		a.syncSettings = syncSet
	}
	a.loadSyncSecrets()
	a.syncLoaded = true
	appearance, err := opened.Appearance(ctx)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	a.appearance = appearance
	soffice, err := opened.SofficePath(ctx)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	a.sofficePath = soffice
	a.sofficeDraft = a.sofficePath
	a.refreshSofficeStatus()
	a.initUpdater()
	if a.page == "" {
		a.page = pageOverview
	}
	a.lastPage = a.page
}

func (a *app) reloadPlans(ctx context.Context) {
	if a.store == nil {
		return
	}
	plans, err := a.store.ListPlans(ctx)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	a.plans = plans
	if len(plans) == 0 {
		a.selectedPlanID = ""
		a.versions = nil
		return
	}
	found := false
	for _, plan := range plans {
		if strconv.FormatInt(plan.ID, 10) == a.selectedPlanID {
			found = true
			break
		}
	}
	if !found {
		a.selectedPlanID = strconv.FormatInt(plans[0].ID, 10)
	}
	a.reloadVersions(ctx)
	a.reloadPublished(ctx)
}

func (a *app) reloadVersions(ctx context.Context) {
	if a.store == nil || a.selectedPlanID == "" {
		a.versions = nil
		a.versionIndex = -1
		return
	}
	planID, err := strconv.ParseInt(a.selectedPlanID, 10, 64)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	versions, err := a.store.ListVersions(ctx, planID)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	a.versions = versions
	if len(versions) == 0 {
		a.versionIndex = -1
		return
	}
	if a.versionIndex < 0 || a.versionIndex >= len(versions) {
		a.versionIndex = len(versions) - 1
	}
}

func (a *app) selectedPlan() *store.Plan {
	if a.selectedPlanID == "" {
		return nil
	}
	planID, err := strconv.ParseInt(a.selectedPlanID, 10, 64)
	if err != nil {
		return nil
	}
	for i := range a.plans {
		if a.plans[i].ID == planID {
			return &a.plans[i]
		}
	}
	return nil
}

func (a *app) selectedVersion() *store.PlanVersion {
	if a.versionIndex < 0 || a.versionIndex >= len(a.versions) {
		return nil
	}
	return &a.versions[a.versionIndex]
}

func (a *app) kindLabel(kind string) string {
	if kind == "system" {
		return locales.PlanKindSystem()
	}
	return locales.PlanKindUser()
}

func formatTime(value time.Time) string {
	return value.Local().Format("2006-01-02 15:04")
}

// clampWindowSize 将默认窗口尺寸钳制到可用屏幕工作区内。
func clampWindowSize(defW, defH, minW, minH int, workArea mygo.Rectangle) (int, int) {
	w, h := defW, defH
	if workArea.Width > 0 && workArea.Width < w {
		w = max(minW, workArea.Width)
		if workArea.Width < minW {
			w = workArea.Width
		}
	}
	if workArea.Height > 0 && workArea.Height < h {
		h = max(minH, workArea.Height)
		if workArea.Height < minH {
			h = workArea.Height
		}
	}
	return w, h
}

func main() {
	a := &app{
		studentSelectedExamIdx: -1,
		studentChartHover:      -1,
		teacherChartHover:      -1,
	}
	a.initProfileState()
	mygo.App.WhenReady(func() {
		a.language = mygo.App.Locale()
		a.load()
		if a.appearance == "" {
			a.appearance = store.AppearanceSystem
		}
		switch a.appearance {
		case store.AppearanceLight:
			mygo.Theme.SetSource(mygo.ThemeLight)
		case store.AppearanceDark:
			mygo.Theme.SetSource(mygo.ThemeDark)
		}
		winW, winH := clampWindowSize(1280, 800, 880, 540, mygo.Screen.PrimaryDisplay().WorkArea)
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:                locales.AppTitle(),
			Width:                winW,
			Height:               winH,
			MinWidth:             880,
			MinHeight:            540,
			StateKey:             "tally",
			TitleBarStyle:        mygo.TitleBarHidden,
			TitleBarHeight:       int(topStripHeight),
			TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
			Content:              ui.View(a.view),
		})
		mygo.App.OnLocaleChanged(func(string) {
			if a.win != nil {
				a.win.SetTitle(locales.AppTitle())
			}
			if a.settingsWin != nil {
				a.settingsWin.SetTitle(locales.NavSettings())
			}
			a.invalidateSettings()
		})
		a.startUpdater()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
	a.stopUpdater()
	if a.store != nil {
		if err := a.store.Close(); err != nil {
			log.Println(err)
		}
	}
}

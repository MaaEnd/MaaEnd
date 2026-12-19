package main

import (
	"github.com/MaaXYZ/MaaEnd/agent/go-service/aerosalvage"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/arenaofgames"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/autodelivery"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/autoecofarm"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/autoessence"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/autofight"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/automission"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/autosell"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/autostockpile"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/autostockstaple"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/batchaddfriends"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/bettersliding"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/blueprintimport"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/captureuid"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/attachregex"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/autoalt"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/camerascan"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/charactercontroller"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/clearhitcount"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/closecloudshell"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/closegame"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/controllername"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/countdown"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/everynthhit"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/exitlauncher"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/expendable"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/expressionrecognition"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/failurecollector"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/falseaction"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/focusocr"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/listcomplete"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/pipelineoverride"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/poststop"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/processrunning"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/repeataction"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/runonce"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/schedule"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/sprayscan"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/subtask"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/textinput"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/common/windowocclusion"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/deliveryjobs"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/dijiangrewards"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/essencefilter"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/ims"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/intelarchive"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/itemtransfer"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/legacyaccount"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/outposttrading"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/resource"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/pullcount"
	puzzle "github.com/MaaXYZ/MaaEnd/agent/go-service/puzzle-solver"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/scenemanager"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/seizedeliveryjobs"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/taskersink/aspectratio"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/taskersink/cursormove"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/taskersink/hdrcheck"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/taskersink/imsreset"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/taskersink/processcheck"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/taskersink/taskfail"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/taskersink/windowhang"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/trialofswordmancy"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/visitfriends"
	webevent202605 "github.com/MaaXYZ/MaaEnd/agent/go-service/webevent/202605"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/yuanyuanmanor"
	"github.com/MaaXYZ/MaaEnd/agent/go-service/ziplineimport"
	"github.com/rs/zerolog/log"
)

func registerAll() {
	// Resource Sink
	resource.EnsureResourcePathSink()

	// Pre-Check Custom
	aspectratio.Register()
	hdrcheck.Register()
	processcheck.Register()
	taskfail.Register()
	cursormove.Register()
	windowhang.Register()

	// Task Lifecycle Sink
	imsreset.Register()

	// General Custom
	subtask.Register()
	failurecollector.Register()
	clearhitcount.Register()
	everynthhit.Register()
	runonce.Register()
	closegame.Register()
	closecloudshell.Register()
	exitlauncher.Register()
	pipelineoverride.Register()
	expressionrecognition.Register()
	focusocr.Register()
	listcomplete.Register()
	expendable.Register()
	attachregex.Register()
	textinput.Register()
	autoalt.Register()
	camerascan.Register()
	sprayscan.Register()
	charactercontroller.Register()
	falseaction.Register()
	controllername.Register()
	windowocclusion.Register()
	repeataction.Register()
	poststop.Register()
	processrunning.Register()
	schedule.Register()

	// Business Custom
	aerosalvage.Register()
	arenaofgames.Register()
	captureuid.Register()
	legacyaccount.Register() // 旧版账号标识迁移，删除时连同 legacyaccount 目录一起删
	autosell.Register()
	blueprintimport.Register()
	puzzle.Register()
	bettersliding.Register()
	essencefilter.Register()
	autoessence.Register()
	dijiangrewards.Register()
	batchaddfriends.Register()
	autoecofarm.Register()
	autodelivery.Register()
	deliveryjobs.Register()
	autofight.Register()
	automission.Register()
	scenemanager.Register()
	seizedeliveryjobs.Register()
	autostockstaple.Register()
	autostockpile.Register()
	ims.Register()
	intelarchive.Register()
	itemtransfer.Register()
	outposttrading.Register()
	webevent202605.Register()
	ziplineimport.Register()
	pullcount.Register()
	trialofswordmancy.Register()
	yuanyuanmanor.Register()
	countdown.Register()
	visitfriends.Register()
	log.Info().
		Msg("All custom components and sinks registered successfully")
}

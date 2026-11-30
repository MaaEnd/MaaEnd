package captureuid

import (
	"testing"

	"github.com/MaaXYZ/MaaEnd/agent/go-service/pkg/pienv"
	maa "github.com/MaaXYZ/maa-framework-go/v4"
)

func TestShouldUseRegistryUIDAndOCRParam(t *testing.T) {
	// CloudWeb is a Win32 controller without local Endfield.exe; it must use OCR with desktop bottom-left ROI.
	if shouldUseRegistryUID(pienv.ControllerKindWin32, "CloudWeb") {
		t.Fatalf("expected CloudWeb to skip registry UID and use OCR")
	}
	cwParam := uidOCRParam(pienv.ControllerKindWin32, "CloudWeb")
	if cwParam.OnlyRec {
		t.Fatalf("expected CloudWeb UID OCR to enable detection (OnlyRec=false)")
	}
	wantCloudWebROI := maa.NewTargetRect(maa.Rect{0, 688, 215, 32})
	if cwParam.ROI != wantCloudWebROI {
		t.Fatalf("CloudWeb ROI = %+v, want %+v", cwParam.ROI, wantCloudWebROI)
	}

	// Local Win32 controller continues using registry UID.
	if !shouldUseRegistryUID(pienv.ControllerKindWin32, "Win32-Front") {
		t.Fatalf("expected Win32-Front to use registry UID")
	}

	// ADB controller keeps mobile safe-area ROI and OnlyRec=true.
	if shouldUseRegistryUID(pienv.ControllerKindAdb, "ADB") {
		t.Fatalf("expected ADB to use OCR")
	}
	adbParam := uidOCRParam(pienv.ControllerKindAdb, "ADB")
	if !adbParam.OnlyRec {
		t.Fatalf("expected ADB UID OCR to keep OnlyRec=true")
	}
	wantAdbROI := maa.NewTargetRect(maa.Rect{60, 690, 155, 25})
	if adbParam.ROI != wantAdbROI {
		t.Fatalf("ADB ROI = %+v, want %+v", adbParam.ROI, wantAdbROI)
	}
}

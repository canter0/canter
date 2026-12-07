"use client";

import { useEffect } from "react";
import { recordAcquisition, type AcquisitionLandingPath } from "@/lib/acquisition";

export function AcquisitionVisit({ landingPath }: { landingPath: AcquisitionLandingPath }) {
  useEffect(() => { void recordAcquisition(landingPath); }, [landingPath]);
  return null;
}

package main

// Diagnostics for the analysis-first LSP are published from document_sync
// via publishAnalysisDiagnostics. This file intentionally no longer invokes
// the execution parser on the edit path (that caused hangs / recursive loads).

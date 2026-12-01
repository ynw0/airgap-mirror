import type {
  ConnectionCheck, AgentOverview, AnalyzeOptions, BatchBundle, BatchDownloadProgress, Bootstrap, DesktopTransferResult,
  Epoch, EpochView, ImportedCapsule, SourceInput, StateCapsule, StateExportResult, SyncPlan, UpstreamState, ValidatedBundle,
  TransferProgress, MaintenanceJob, GCCandidatesPage, RepairIssuesPage, ExportJob, CatalogReclaimResult,
} from './types'

type AppBridge = {
  GetArchiveSettings(server: boolean): Promise<{months: number; directory: string}>
  SetArchiveMonths(server: boolean, months: number): Promise<void>
  RecordActivity(action: string, state: string): Promise<void>
  Bootstrap(): Promise<Bootstrap>
  ConnectAgent(baseURL: string, token: string): Promise<AgentOverview>
  DiagnoseAgent(baseURL: string, token: string): Promise<ConnectionCheck[]>
  RefreshAgent(): Promise<AgentOverview>
  DisconnectAgent(): Promise<void>
  CreateSource(input: SourceInput): Promise<AgentOverview>
  UpdateSource(input: SourceInput): Promise<AgentOverview>
  DeleteSource(id: string): Promise<AgentOverview>
  ListAgentEpochs(sourceID: string): Promise<Epoch[]>
  CancelEpoch(epochID: string): Promise<AgentOverview>
  CancelExportJob(id: string): Promise<void>
  ListExportJobs(): Promise<ExportJob[]>
  DownloadExportJob(id: string, destination: string): Promise<void>
  ReclaimCatalogHistory(sourceID: string): Promise<CatalogReclaimResult>
  SaveDiagnosticReport(report: string): Promise<string>
  PickStateDestination(): Promise<string>
  ExportStateCapsule(sourceIDs: string[], destination: string): Promise<StateExportResult>
  PickCapsuleFile(): Promise<string>
  PickDownloadDirectory(): Promise<string>
  PickBatchDirectory(): Promise<string>
  ImportCapsule(path: string): Promise<ImportedCapsule>
  ListCapsules(): Promise<StateCapsule[]>
  ProbeSource(capsuleID: string, sourceID: string, upstreamURL: string, indexURL: string): Promise<UpstreamState>
  CancelLocalEpoch(epochID: string): Promise<void>
  DeleteLocalEpoch(epochID: string): Promise<void>
  AnalyzeSource(capsuleID: string, sourceID: string, opts: AnalyzeOptions): Promise<SyncPlan>
  ListEpochs(capsuleID: string, sourceID: string): Promise<Epoch[]>
  ResumeEpoch(epochID: string): Promise<EpochView>
  DownloadBatch(batchID: string, destination: string, concurrency: number): Promise<BatchBundle>
  RedownloadBatch(batchID: string, destination: string, concurrency: number): Promise<BatchBundle>
  PauseDownload(batchID: string): Promise<void>
  BatchProgress(batchID: string): Promise<BatchDownloadProgress>
  ValidateBatchDirectory(path: string): Promise<ValidatedBundle>
  TransferBatchDirectory(path: string, opts: {chunkSize: number; requestId?: string}): Promise<DesktopTransferResult>
  PauseTransfer(batchID: string): Promise<void>
  StartInventory(sourceID: string): Promise<MaintenanceJob>
  StartIncrementalInventory(sourceID: string): Promise<MaintenanceJob>
  StartRepair(sourceID: string): Promise<MaintenanceJob>
  StartIntegrity(sourceID: string, mibPerSecond: number): Promise<MaintenanceJob>
  ApproveRepairReplacement(jobID: string, approve: boolean): Promise<void>
  RepairIssues(jobID: string, after: string, limit: number): Promise<RepairIssuesPage>
  CancelRepairReport(jobID: string): Promise<void>
  ExportCompleteRepairReport(jobID: string): Promise<{path: string; count: number}>
  ExportRepairCapsule(sourceID: string, jobID: string, destination: string): Promise<StateExportResult>
  StartGC(sourceID: string, execute: boolean): Promise<MaintenanceJob>
  ListMaintenance(sourceID: string, limit: number): Promise<MaintenanceJob[]>
  GetMaintenance(jobID: string): Promise<MaintenanceJob>
  CancelMaintenance(jobID: string): Promise<MaintenanceJob>
  PauseMaintenance(jobID: string): Promise<MaintenanceJob>
  ResumeMaintenance(jobID: string): Promise<MaintenanceJob>
  GCCandidates(jobID: string, after: string, limit: number): Promise<GCCandidatesPage>
}

declare global {
  interface Window {
    go?: { main?: { App?: AppBridge } }
    runtime?: {
      EventsOn(name: string, callback: (...data: unknown[]) => void): () => void
    }
  }
}

export function app(): AppBridge {
  const bridge = window.go?.main?.App
  if (!bridge) throw new Error('桌面桥接不可用')
  return bridge
}

export function onEvent<T>(name: string, callback: (payload: T) => void): () => void {
  const runtime = window.runtime
  if (!runtime) return () => undefined
  return runtime.EventsOn(name, (...data: unknown[]) => callback(data[0] as T))
}

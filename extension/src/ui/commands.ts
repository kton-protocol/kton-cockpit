// The workbench's commands, as the extension registers them: one table, so a test reaches the same handler the
// registered command runs (VS Code itself stays in extension.ts).
import type { Subject } from "../composition/slots.js";
import { CMD, type Workbench } from "./controller.js";

/** Each command id with its handler on the current workbench (undefined while it is being rebuilt). */
export function workbenchCommands(wb: () => Workbench | undefined): ReadonlyArray<readonly [string, (...args: never[]) => unknown]> {
  return [
    // the user's Refresh runs the poll job itself (skipped while a poll runs), never a second poll beside it
    [CMD.refresh, () => wb()?.refreshNow()],
    [CMD.openDecision, (msg: string) => wb()?.openDecision(msg)],
    [CMD.chooseOption, (msg: string, option: string) => wb()?.chooseOption(msg, option)],
    // the Decisions view: an option opens the sign dialog; Actions… picks Reject, Answer differently or the lane's session
    [CMD.decideOption, (msg: string, option: string) => wb()?.decideOption(msg, option)],
    [CMD.decisionActions, (n?: { id?: string }) => wb()?.decisionActions(n?.id)],
    [CMD.openThread, (msg: string) => wb()?.openThread(msg)],
    [CMD.archiveMessages, () => wb()?.openArchiveMessages()],
    [CMD.archiveDecisions, () => wb()?.openArchiveDecisions()],
    [CMD.answerActions, (n?: { id?: string }) => wb()?.answerActions(n?.id)],
    [CMD.switchSurface, (name?: string) => wb()?.switchSurface(name)],
    [CMD.showProblems, () => wb()?.showProblems()],
    [CMD.openRecorder, () => wb()?.openRecorder()],
    [CMD.ask, () => wb()?.askCommand()],
    [CMD.printJobsTree, () => wb()?.printJobsTree()],
    [CMD.showJobs, () => wb()?.showJobs()],
    [CMD.say, () => wb()?.sayCommand()],
    [CMD.compose, () => wb()?.composeCommand()],
    [CMD.openSlot, (key: string, subject: Subject) => wb()?.openSlot(key, subject)],
    [CMD.openEntry, (key: string) => wb()?.openEntry(key)],
    [CMD.openArchitecture, () => wb()?.openArchitecture()],
    [CMD.openFederation, () => wb()?.openArchitecture("data")],
    [CMD.openById, (id?: string) => wb()?.openById(typeof id === "string" ? id : undefined)],
  ];
}

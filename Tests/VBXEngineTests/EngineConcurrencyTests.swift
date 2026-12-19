import Dispatch
import Foundation
import Testing

@testable import VBXEngine

/// A session's calls are not serialised (vbx-7it5): a read answers while a
/// long call — `wait_phase2`, the first history walk — is still inside Go.
/// Each test holds one call inside the engine through the `beforeCall` hook,
/// which runs on the engine's call queue, and shows what happens meanwhile.
/// Under the old actor every one of these deadlocked: the held call kept the
/// actor, and the read queued behind it.
private var demoPath: String {
    URL(fileURLWithPath: #filePath)
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .deletingLastPathComponent()
        .appendingPathComponent("Fixtures/demo")
        .path
}

/// Holds the first call to `method` on the engine's queue until released.
private final class Hold: @unchecked Sendable {
    let method: String
    private let entered = DispatchSemaphore(value: 0)
    private let gate = DispatchSemaphore(value: 0)
    private let lock = NSLock()
    private var held = false
    private(set) var queueLabel = ""

    init(_ method: String) { self.method = method }

    var hook: @Sendable (String) -> Void {
        { [self] name in
            guard name == method else { return }
            lock.lock()
            let first = !held
            held = true
            lock.unlock()
            guard first else { return }
            queueLabel = String(cString: __dispatch_queue_get_label(nil))
            entered.signal()
            gate.wait()
        }
    }

    /// Suspends, without blocking a cooperative thread, until the held call
    /// is inside the hook.
    func untilEntered() async {
        await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
            DispatchQueue.global().async {
                self.entered.wait()
                c.resume()
            }
        }
    }

    func release() { gate.signal() }
}

@Test("Reads answer while a long engine call is still in flight", .timeLimit(.minutes(1)))
func readsRunBesideALongCall() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: demoPath)
    let hold = Hold("wait_phase2")
    await engine.setBeforeCall(hold.hook)

    let long = Task { try await engine.waitForPhase2() }
    await hold.untilEntered()

    // wait_phase2 is parked inside the engine; these must not queue behind it.
    let info = try await engine.info()
    #expect(info.issueCount == 18)
    let issues = try await engine.issues()
    #expect(issues.count == 18)
    _ = try await engine.readiness()
    _ = try await engine.graphEdges()

    hold.release()
    let metrics = try await long.value
    #expect(metrics.phase2Ready)
    await engine.close()
}

@Test("An engine call runs on the engine's queue, not the cooperative pool", .timeLimit(.minutes(1)))
func callsRunOnTheEngineQueue() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: demoPath, skipPhase2: true)
    let hold = Hold("info")
    await engine.setBeforeCall(hold.hook)

    let call = Task { try await engine.info() }
    await hold.untilEntered()
    #expect(hold.queueLabel == BeadsEngine.callQueue.label)
    hold.release()
    _ = try await call.value
    await engine.close()
}

@Test("Closing during a call detaches the handle at once and releases it after", .timeLimit(.minutes(1)))
func closeWaitsForTheCallInFlight() async throws {
    let engine = BeadsEngine()
    _ = try await engine.open(path: demoPath)
    let hold = Hold("wait_phase2")
    await engine.setBeforeCall(hold.hook)

    let long = Task { try await engine.waitForPhase2() }
    await hold.untilEntered()

    await engine.close()
    #expect(await !engine.isOpen)
    await #expect(throws: EngineError.self) { try await engine.info() }

    // The session the held call is using was not torn down under it.
    hold.release()
    let metrics = try await long.value
    #expect(metrics.phase2Ready)

    // And the engine opens again cleanly afterwards.
    let info = try await engine.open(path: demoPath, skipPhase2: true)
    #expect(info.issueCount == 18)
    await engine.close()
}

@Test("A call made while an open is in progress runs on the new session", .timeLimit(.minutes(1)))
func callsWaitForAnOpenInProgress() async throws {
    let engine = BeadsEngine()
    let hold = Hold("open")
    await engine.setBeforeCall(hold.hook)

    // The open is held inside the engine, before any handle exists.
    let opening = Task { try await engine.open(path: demoPath, skipPhase2: true) }
    await hold.untilEntered()

    // Without the wait, this read would find no handle and throw notOpen.
    let read = Task { try await engine.issues() }
    try await Task.sleep(for: .milliseconds(50))
    hold.release()
    _ = try await opening.value
    #expect(try await read.value.count == 18)
    await engine.close()
}

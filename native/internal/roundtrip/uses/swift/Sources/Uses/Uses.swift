import Foundation
import Roundtrip

// The implementation of package uses, with Foundation only.

func makeMixer() throws -> any Mixer { Mixing() }

final class Mixing: Mixer {
    func pair(p: Pair) throws -> Pair {
        var p = p
        p.n = p.r.counts.reduce(0, +)
        p.inner = p.r.inner
        return p
    }

    func kinds(rs: [Record]) -> [Kind] { rs.map(\.kind) }

    func next(c: any Counter) -> Int { c.next() }

    @MainActor func stage() -> any Stage { Staging() }
}

// A class that conforms on the main actor alone: casting an object of it to
// Stage fails on other threads.
#if compiler(>=6.2)
@MainActor final class Staging: @MainActor Stage {
    func raise(n: Int) -> Int { n + 1 }
    func any() -> Int { 0 }
}
#else
final class Staging: Stage {
    @MainActor func raise(n: Int) -> Int { n + 1 }
    func any() -> Int { 0 }
}
#endif

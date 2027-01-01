package co.gabber.expenseledger

fun main() {
    val owner = "a".repeat(64)
    val date = "2026-12-16"
    val binding = requireNotNull(LiveStepCount.bind(owner, date, 1000))
    check(binding.accepts(owner, date, 1010))
    check(!binding.accepts(owner, date, 1000))
    check(!binding.accepts(owner, date, 999))
    check(!binding.accepts("b".repeat(64), date, 1010))
    check(!binding.accepts(owner, "2026-12-17", 1010))
    check(!binding.copy(value = 1010).accepts(owner, date, 1005))
    check(LiveStepCount.bind("", date, 1) == null)
    check(LiveStepCount.bind(owner, null, 1) == null)
    check(LiveStepCount.bind(owner, date, -1) == null)
    check(LiveStepCount.bind(owner, date, null) == null)
    println("Phone counter identity, date and monotonicity checks passed.")
}

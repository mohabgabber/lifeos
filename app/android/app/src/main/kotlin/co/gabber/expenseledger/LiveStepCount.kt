package co.gabber.expenseledger

// Kept only inside the app process. Neither the account binding nor the
// counter is a credential. A reading never changes the panel's expiration.
internal data class LiveStepCount(val owner: String, val day: String, val value: Long) {
    fun accepts(source: String, date: String, count: Long): Boolean =
        owner == source && day == date && count > value

    companion object {
        fun bind(owner: String?, day: String?, count: Long?): LiveStepCount? {
            if (owner == null || !owner.matches(Regex("[0-9a-f]{64}")) ||
                day == null || !day.matches(Regex("[0-9]{4}-[0-9]{2}-[0-9]{2}")) ||
                count == null || count < 0) return null
            return LiveStepCount(owner, day, count)
        }
    }
}

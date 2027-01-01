package co.gabber.expenseledger

fun main(){
    val m=60000L
    fun input(id:String,a:Int,b:Int,work:Boolean=false)=mapOf("id" to id,"start" to a*m,"end" to b*m,"work" to work)
    val windows=ScheduleUsage.parse(listOf(input("meetingA",10,35),input("meetingB",25,40),
        input("workblock",1,120,true),input("bad",1,60),input("inverted",50,25)))
    check(windows.size==3)
    val phone=listOf(0L to 19*m, 15*m to 20*m, 27*m to 50*m)
    val results=ScheduleUsage.minutes(windows,phone,12*m,49*m)
    check(results==mapOf("meetingScreen" to 21.0, "workScreen" to 30.0,
        "during:meetingA" to 16.0, "during:meetingB" to 13.0, "during:workblock" to 30.0)) { results }
    check(ScheduleUsage.minutes(windows,phone,120*m,150*m).isEmpty())
    check(ScheduleUsage.minutes(windows,phone,54*m,63*m)==mapOf("workScreen" to 0.0,"during:workblock" to 0.0))
    check(ScheduleUsage.minutes(windows,phone,130*m,99*m).isEmpty())
    println("Passed overlapping meetings, screen interval deduplication, invalid intervals, zero usage and permission boundaries.")
}

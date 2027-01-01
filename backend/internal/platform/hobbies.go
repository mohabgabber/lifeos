package platform

const HobbyPlayers = `SELECT m.id,m.name FROM members m LEFT JOIN lifeos_app_policy p ON m.id=p.member AND p.app='hobbies'
 LEFT JOIN lifeos_access l ON m.id=l.member WHERE m.active AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))`

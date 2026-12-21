package pool

import "time"

func parseDate(value string) (time.Time, error) {
	return time.Parse(dateLayout, value)
}

func addMonthsClamped(date time.Time, months int) time.Time {
	year, month, day := date.Date()
	first := time.Date(year, month+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	lastDay := first.AddDate(0, 1, -1).Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, time.UTC)
}

func scheduleDueDates(startsOn string, count int32) ([]string, error) {
	start, err := parseDate(startsOn)
	if err != nil {
		return nil, err
	}
	dueDates := make([]string, 0, count)
	for i := int32(0); i < count; i++ {
		dueDates = append(dueDates, addMonthsClamped(start, int(i)).Format(dateLayout))
	}
	return dueDates, nil
}

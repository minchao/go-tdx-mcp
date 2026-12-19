package tdxadapter

import (
	"context"
	"strings"
	"testing"
)

func TestTrainPosition(t *testing.T) {
	c := newTestClient(t, newFakeTDX(t), nil)
	out, err := c.TrainPosition(context.Background(), TrainPositionInput{TrainNo: "0113"})
	if err != nil || !out.Running || out.TrainNo != "113" || out.Station != "板橋" || out.Status != "已離站" || out.DelayMinutes != 3 || out.TrainType != "自強" {
		t.Errorf("out = %+v, err = %v", out, err)
	}
	out, err = c.TrainPosition(context.Background(), TrainPositionInput{TrainNo: "999"})
	if err != nil || out.Running || len(out.Notes) == 0 {
		t.Errorf("not running: out = %+v, err = %v", out, err)
	}
	if _, err := c.TrainPosition(context.Background(), TrainPositionInput{TrainNo: "1234a"}); err == nil {
		t.Error("want an error")
	}
}

func TestRailSeatsTRA(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	// testNow is 08:00: the default window is 08:00–12:00.
	out, err := c.RailSeats(context.Background(), RailSeatsInput{System: "tra", Origin: "臺北", Destination: "彰化"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Trains[0].TrainNo != "109" || out.Trains[0].Standard != "座位有限" || out.Trains[0].Business != "已售完" ||
		out.Trains[1].Departure != "09:00" || out.Trains[1].Fare != 523 {
		t.Errorf("out = %+v", out)
	}
	if !strings.Contains(f.calls()[len(f.calls())-1], "/DepartureTime/0800/to/1200") {
		t.Errorf("calls = %v", f.calls())
	}
}

func TestRailSeatsTHSR(t *testing.T) {
	f := newFakeTDX(t)
	c := newTestClient(t, f, nil)
	// Budget 2 = stations + seats: no room for the timetable.
	out, err := c.RailSeats(context.Background(), RailSeatsInput{System: "thsr", Origin: "台北", Destination: "台中"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 2 || out.Trains[0].Departure != "" || !strings.Contains(strings.Join(out.Notes, ""), "沒有時刻") {
		t.Errorf("without timetable: %+v", out)
	}
	// Stations and seats are now cached, so the timetable fits: the 06:31
	// train is before the 08:00 window.
	out, err = c.RailSeats(context.Background(), RailSeatsInput{System: "thsr", Origin: "台北", Destination: "台中"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Count != 1 || out.Trains[0].TrainNo != "0601" || out.Trains[0].Departure != "08:21" || out.Trains[0].Standard != "座位有限" || out.Trains[0].Business != "尚有座位" {
		t.Errorf("with timetable: %+v", out)
	}
	out, err = c.RailSeats(context.Background(), RailSeatsInput{System: "thsr", Origin: "台北", Destination: "台中", TrainNo: "105"})
	if err != nil || out.Count != 1 || out.Trains[0].Standard != "已售完" {
		t.Errorf("train_no: %+v, err %v", out, err)
	}
	for _, in := range []RailSeatsInput{{System: "metro", Origin: "a", Destination: "b"}, {System: "tra", Origin: "臺北", Destination: "彰化", DepartFrom: "10:00", DepartTo: "09:00"}} {
		if _, err := c.RailSeats(context.Background(), in); err == nil {
			t.Errorf("%+v: want an error", in)
		}
	}
}

func TestMetroInfo(t *testing.T) {
	c := newTestClient(t, newFakeTDX(t), nil)
	ctx := context.Background()
	out, err := c.MetroInfo(ctx, MetroInfoInput{RailSystem: "北捷", Info: "first_last", Station: "台北車站"})
	if err != nil || len(out.FirstLast) != 2 {
		t.Fatalf("first_last = %+v, err = %v", out, err)
	}
	if bl, r := out.FirstLast[0], out.FirstLast[1]; bl.Toward != "南港展覽館" || bl.Days != "每天" || bl.Last != "00:22" || r.Toward != "淡水" || r.Days != "週一、二、三、四、五" {
		t.Errorf("first_last = %+v", out.FirstLast)
	}

	out, err = c.MetroInfo(ctx, MetroInfoInput{RailSystem: "TRTC", Info: "frequency", Line: "bl"})
	if err != nil || len(out.Frequency) != 1 {
		t.Fatalf("frequency = %+v, err = %v", out, err)
	}
	f := out.Frequency[0]
	if f.Days != "平日" || f.Operation != "06:00–24:00" || f.Headways[0].Period != "07:00–09:00" || !f.Headways[0].Peak || f.Headways[1].Minutes != "8–10" {
		t.Errorf("frequency = %+v", f)
	}
	if out, _ := c.MetroInfo(ctx, MetroInfoInput{RailSystem: "TRTC", Info: "frequency", Station: "公館"}); len(out.Frequency) != 1 || out.Frequency[0].Line != "G" {
		t.Errorf("frequency by station = %+v", out.Frequency)
	}

	out, err = c.MetroInfo(ctx, MetroInfoInput{RailSystem: "TRTC", Info: "travel_time", Station: "台北車站", ToStation: "公館"})
	if err != nil || out.TravelTime == nil || out.TravelTime.Minutes != 5 || out.TravelTime.Stops != 2 || out.Station.StationID != "R10" {
		t.Errorf("travel_time = %+v, err = %v", out.TravelTime, err)
	}
	out, _ = c.MetroInfo(ctx, MetroInfoInput{RailSystem: "TRTC", Info: "travel_time", Station: "公館", ToStation: "台北車站"})
	if out.TravelTime != nil || len(out.Notes) == 0 {
		t.Errorf("no route: %+v", out)
	}

	for _, in := range []MetroInfoInput{
		{RailSystem: "TRTC", Info: "first_last"},
		{RailSystem: "TRTC", Info: "travel_time", Station: "公館"},
		{RailSystem: "TRTC", Info: "fares"},
		{RailSystem: "KLRT", Info: "frequency"}, // Frequency has five systems only
	} {
		if _, err := c.MetroInfo(ctx, in); err == nil {
			t.Errorf("%+v: want an error", in)
		}
	}
}

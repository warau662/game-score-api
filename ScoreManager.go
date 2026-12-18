package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"

	_ "github.com/lib/pq"
)

type PlayerInfo struct {
	//プレイヤー名
	Name string `json:"name"`
	//プレイヤースコア
	Score float32 `json:"score"`
}

// スコア、プレイヤー名を保存するデータベース
var db *sql.DB

// 送られたデータが不正でないかチェックするキー
const apikey = "my-secret-api-key-12345"

// キーがあっているかチェックする関数
func isValidAPIKey(r *http.Request) bool {

	//リクエストのヘッダー部分を代入する
	clientKey := r.Header.Get("X-API-KEY")
	//ヘッダーのキーが設定したキーとあっているかをbool値で返す。
	return clientKey == apikey
}

func setCORSHeaders(w http.ResponseWriter, r *http.Request) bool {

	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "Get, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-KEY, X-Limit")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}

	return false
}

// 送られたスコアをデータベースに保存する関数
func saveScore(w http.ResponseWriter, r *http.Request) {

	if setCORSHeaders(w, r) {
		return
	}

	//送られたデータのキーがあっているかをチェック。不正なデータならば、エラーで終了
	if !isValidAPIKey(r) {
		http.Error(w, "Forrbidden: Invalid API Key", http.StatusForbidden)
		return
	}

	//送られたリクエストがPOSTでなければ、エラーで終了
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	//プレイヤー情報を格納するPlayerInfoを定義
	var playerInfo PlayerInfo

	//デコーダーで送られたJSON形式のデータをPlayerInfoの形に直してplayerInfoに書き込む
	err := json.NewDecoder(r.Body).Decode(&playerInfo)
	//書き込みに失敗したときの処理。エラーで終了。
	if err != nil {
		log.Println("Json decode failed:", err)
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}
	//関数の終了時にrのBodyを閉じる。
	defer r.Body.Close()

	//SQLでの処理、文字列として定義し、db.Execで実行する。
	insertSQL := `INSERT INTO ranking (name,score) VALUES($1,$2);`

	//Execで実行。実行できたかどうかだけを取りたいため、1つ目の返り値は使わない。
	//VALUES($1,$2)には、playerInfo.Name, playerInfo.Scoreを入れる
	_, err = db.Exec(insertSQL, playerInfo.Name, playerInfo.Score)

	//データベースへの書き込みができなければエラーで終了。
	if err != nil {
		log.Println("Insert failed:", err)
		http.Error(w, "Database error", http.StatusInternalServerError)
		return
	}

	//
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	response := map[string]string{"message": "Score saved successfully"}
	json.NewEncoder(w).Encode(response)
}

// データベースのスコアをUnityに送るための関数
func sendScore(w http.ResponseWriter, r *http.Request) {

	if setCORSHeaders(w, r) {
		return
	}

	//キーのチェック
	if !isValidAPIKey(r) {
		http.Error(w, "Forbidden: Invalid API Key", http.StatusForbidden)
		return
	}

	//リクエストがGETであるかチェック。あっていなければエラーで終了。
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	const max = 30
	limit := 10

	if limitStr := r.Header.Get("X-Limit"); limitStr != "" {
		count, err := strconv.Atoi(limitStr)
		if err != nil || count <= 0 {
			http.Error(w, "Invalid X-Limit header", http.StatusBadRequest)
			return
		}
		if count > max {
			limit = max
		} else {
			limit = count
		}
	}

	//SQLでの処理を文字列で定義。データベースのスコア上位１０人のデータを取得
	scoreSQL := `SELECT name,score FROM ranking ORDER BY score DESC LIMIT $1;`

	//scoreSQLの処理を実行。今回は取り出したデータを使うので、これをrowsに代入。
	rows, err := db.Query(scoreSQL, limit)

	//データの取得に失敗したらエラーで終了。
	if err != nil {
		http.Error(w, "Get score faild", http.StatusInternalServerError)
		return
	}
	//関数の終了時にrowsを閉じる。
	defer rows.Close()

	//上位１０人のプレイヤー情報を入れるためのスライスを定義。
	var ranking []PlayerInfo

	//Next関数を使うことで、見ているデータが空になるまで移動しながら参照する。
	for rows.Next() {

		var p PlayerInfo

		//Scanを使うことで、rowsから取り出したプレイヤー名とスコアをPlayerInfoに書き込む。
		//失敗すれば、その行は無視する。
		if err := rows.Scan(&p.Name, &p.Score); err != nil {
			log.Println("Scan err:", err)
			continue
		}

		//ランキングのスライスにPlayerInfoを追加する。
		ranking = append(ranking, p)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	//ランキングをJSON形式にしてクライアントに送る。
	json.NewEncoder(w).Encode(ranking)

}

func main() {

	//データベースのURLを取得する。
	connStr := os.Getenv("DATABASE_URL")
	if connStr == "" {
		log.Fatal("DATABASE_URL environment variable is not set")
	}

	var err error
	//データベース接続用のオブジェクトを、PostgresSQL用のドライバで用意する。
	db, err = sql.Open("postgres", connStr)
	if err != nil {
		log.Fatal("Failed to connect to database:", err)
	}
	//関数の終了時にデータベースを閉じる。
	defer db.Close()

	//SQLでの処理。ID、プレイヤー名、スコアを入れるテーブルが無ければ作成する。
	createTable := `CREATE TABLE IF NOT EXISTS ranking(id SERIAL PRIMARY KEY, name TEXT, score REAL);`

	//SQLで実行。できなければエラーで終了。
	_, err = db.Exec(createTable)
	if err != nil {
		log.Fatal("Failed to create table:", err)
	}

	//リクエストが送られたURLによって、ハンドラを設定する。
	http.HandleFunc("/save", saveScore)
	http.HandleFunc("/ranking", sendScore)

	//PORT番号を取得。デフォルトは8080
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	//指定されたPORTでリクエストの受付をする。
	log.Printf("Server running on :%s...", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}

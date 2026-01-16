import React, { useState } from 'react';
import { useKeycloak } from '@react-keycloak/web';

type ReportRecord = {
  user_id: string;
  prosthesis_id: string;
  report_date: string;
  usage_count: number;
  total_usage_minutes: number;
  avg_battery_level: number;
  commands_executed: number;
  last_activity: string;
  data_period_start: string;
  data_period_end: string;
  created_at: string;
};

const ReportPage: React.FC = () => {
  const { keycloak, initialized } = useKeycloak();

  const [loadingTable, setLoadingTable] = useState(false);
  const [loadingFile, setLoadingFile] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [reports, setReports] = useState<ReportRecord[]>([]);
  const [downloadUrl, setDownloadUrl] = useState<string | null>(null);

  const apiBase = process.env.REACT_APP_API_URL;

  /**
   * Загрузка отчёта в виде JSON для отображения таблицы
   */
  const loadReportData = async () => {
    if (!keycloak?.token) {
      setError('Not authenticated');
      return;
    }

    try {
      setLoadingTable(true);
      setError(null);

      const response = await fetch(
        `${apiBase}/reports?format=json`,
        {
          headers: {
            Authorization: `Bearer ${keycloak.token}`,
          },
        }
      );

      if (!response.ok) {
        throw new Error(`HTTP error ${response.status}`);
      }

      const data: ReportRecord[] = await response.json();
      setReports(data);
      setDownloadUrl(null); // invalidate previous download link
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load report data');
    } finally {
      setLoadingTable(false);
    }
  };

  /**
   * Получение CDN-ссылки и скачивание файла
   */
  const downloadReportFile = async () => {
    if (!keycloak?.token) {
      setError('Not authenticated');
      return;
    }

    try {
      setLoadingFile(true);
      setError(null);

      const response = await fetch(`${apiBase}/reports`, {
        headers: {
          Authorization: `Bearer ${keycloak.token}`,
        },
      });

      if (!response.ok) {
        throw new Error(`HTTP error ${response.status}`);
      }

      const { url } = await response.json();

      setDownloadUrl(url);

      // Открываем файл в новой вкладке (или скачиваем)
      window.open(url, '_blank', 'noopener,noreferrer');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to download report');
    } finally {
      setLoadingFile(false);
    }
  };

  if (!initialized) {
    return <div className="p-4">Loading authentication...</div>;
  }

  if (!keycloak.authenticated) {
    return (
      <div className="flex flex-col items-center justify-center min-h-screen bg-gray-100">
        <button
          onClick={() => keycloak.login()}
          className="px-4 py-2 bg-blue-600 text-white rounded hover:bg-blue-700"
        >
          Login
        </button>
      </div>
    );
  }

  return (
    <div className="flex flex-col min-h-screen bg-gray-100 p-6">
      <div className="bg-white rounded-lg shadow-md p-6">
        <h1 className="text-2xl font-bold mb-6">Usage Reports</h1>

        <div className="flex gap-4 mb-6">
          <button
            onClick={loadReportData}
            disabled={loadingTable}
            className={`px-4 py-2 rounded text-white ${
              loadingTable
                ? 'bg-gray-400 cursor-not-allowed'
                : 'bg-blue-500 hover:bg-blue-600'
            }`}
          >
            {loadingTable ? 'Loading data...' : 'Load Report Data'}
          </button>

          <button
            onClick={downloadReportFile}
            disabled={loadingFile}
            className={`px-4 py-2 rounded text-white ${
              loadingFile
                ? 'bg-gray-400 cursor-not-allowed'
                : 'bg-green-600 hover:bg-green-700'
            }`}
          >
            {loadingFile ? 'Preparing file...' : 'Download Report'}
          </button>
        </div>

        {error && (
          <div className="mb-6 p-4 bg-red-100 text-red-700 rounded">
            {error}
          </div>
        )}

        {downloadUrl && (
          <div className="mb-6 p-4 bg-green-50 text-green-700 rounded">
            Report is ready:&nbsp;
            <a
              href={downloadUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="underline"
            >
              {downloadUrl}
            </a>
          </div>
        )}

        {reports.length > 0 && (
          <div className="overflow-x-auto">
            <table className="min-w-full border border-gray-300 border-collapse">
              <thead className="bg-gray-100">
                <tr>
                  {Object.keys(reports[0]).map((key) => (
                    <th
                      key={key}
                      className="border border-gray-300 px-3 py-2 text-left text-sm font-semibold"
                    >
                      {key}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {reports.map((report, index) => (
                  <tr
                    key={index}
                    className={index % 2 === 0 ? 'bg-white' : 'bg-gray-50'}
                  >
                    {Object.values(report).map((value, i) => (
                      <td
                        key={i}
                        className="border border-gray-300 px-3 py-2 text-sm"
                      >
                        {String(value)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}

        {reports.length === 0 && !loadingTable && (
          <div className="text-gray-500">
            No report data loaded yet.
          </div>
        )}
      </div>
    </div>
  );
};

export default ReportPage;

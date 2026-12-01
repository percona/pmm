import axios from 'axios';
import { ProblemsResponse } from './problems.types';

export const getProblems = async (): Promise<ProblemsResponse> => {
  const { data } = await axios.get<ProblemsResponse>('/v1/home/problems');

  return data;
};
